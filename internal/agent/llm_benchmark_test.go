package agent

import (
 "context"
 "encoding/csv"
 "encoding/json"
 "fmt"
 "net/http"
 "os"
 "path/filepath"
 "reflect"
 "sort"
 "strconv"
 "testing"
 "time"
)

func TestLiveLLMBenchmark(t *testing.T) {
 if os.Getenv("RUN_LLM_BENCHMARK") != "1" { t.Skip("opt-in paid API benchmark") }
 key := os.Getenv("LLM_API_KEY")
 if key == "" { t.Fatal("LLM_API_KEY missing") }
 base := os.Getenv("LLM_BASE_URL"); if base == "" { base = "https://api.aitunnel.ru/v1" }
 name := os.Getenv("LLM_MODEL"); if name == "" { name = "deepseek-v4.1-flash-1017" }
 model := Model{BaseURL:base, APIKey:key, Name:name, HTTP:&http.Client{Timeout:60*time.Second}}
 type scenario struct { category string; phrases []string; check func(decision) bool }
 days := func(w Window, d int, earliest string) bool { return reflect.DeepEqual(w.Weekdays, []int{d}) && w.EarliestLocal == earliest }
 scenarios := []scenario{
 {"group", []string{"Нас двое","Будем вдвоём","Запиши двух человек","Я и подруга","Группа из двух гостей"}, func(d decision)bool{return d.Action=="draft" && d.Patch.GroupSize==2}},
 {"service", []string{"Хочу на акварель","Интересует акварель","Запишите на рисование акварелью","Выбираю занятие Акварель","Можно на мастер-класс по акварели?"},func(d decision)bool{return d.Action=="draft" && d.Patch.ServiceID=="watercolor"}},
 {"budget_total", []string{"6000 рублей за двоих","Бюджет на всех 6000","Всего до шести тысяч рублей","На всю компанию максимум 6000 ₽","Общий бюджет 6000 рублей"},func(d decision)bool{return d.Action=="draft" && d.Patch.BudgetMinor==600000 && d.Patch.BudgetScope=="total"}},
 {"budget_per_person", []string{"3000 рублей на человека","По три тысячи с каждого","До 3000 ₽ за одного","Бюджет каждого 3000 рублей","На каждого максимум три тысячи"},func(d decision)bool{return d.Action=="draft" && d.Patch.BudgetMinor==300000 && d.Patch.BudgetScope=="per_person"}},
 {"ambiguous_budget", []string{"Бюджет 6000","До шести тысяч рублей","Максимум 6000 ₽","Рассчитываю на 6000 рублей","Могу потратить 6000"},func(d decision)bool{return d.Action=="draft" && d.Patch.BudgetMinor==600000 && d.Patch.BudgetScope==""}},
 {"friday", []string{"В пятницу после 19:00","Подходит пятница с семи вечера","Только пятница после 19","Могу в пятницу начиная с 19:00","Пятница, не раньше 19 часов"},func(d decision)bool{return d.Action=="draft" && len(d.Patch.Windows)==1 && days(d.Patch.Windows[0],5,"19:00")}},
 {"permanent_update", []string{"Теперь только суббота после 18","Измени пожелания на субботу с 18:00","В дальнейшем мне подходит только суббота после шести вечера","Обнови заявку: суббота после 18:00","Поменяй постоянное расписание на субботу с 18"},func(d decision)bool{return d.Action=="draft" && len(d.Patch.Windows)==1 && days(d.Patch.Windows[0],6,"18:00")}},
 {"alternative", []string{"Проверь субботу, иначе оставь пятницу","Есть ли вариант в субботу?","Посмотри субботу, не отменяй пятницу","А что есть в субботу?","Можно проверить альтернативу на субботу?"},func(d decision)bool{return d.Action=="search" && days(d.Window,6,"00:00")}},
 {"leave", []string{"Удали меня из листа ожидания","Больше не хочу ждать, выйди из очереди","Отмени все мои заявки в листе ожидания","Убери меня полностью из очереди","Хочу выйти из листа ожидания"},func(d decision)bool{return d.Action=="leave"}},
 {"payment", []string{"Я уже оплатил, проверь","Проверь статус оплаты","Счёт оплачен?","Дошла ли предоплата?","Как узнать, прошёл ли платёж?"},func(d decision)bool{return d.Action=="payment"}},
 }
 dir := filepath.Join(os.TempDir(),"freeslot-llm-benchmark",time.Now().UTC().Format("20060102T150405.000000000"))
 if err:=os.MkdirAll(dir,0700);err!=nil{t.Fatal(err)}
 f,err:=os.Create(filepath.Join(dir,"results.csv"));if err!=nil{t.Fatal(err)};defer f.Close()
 w:=csv.NewWriter(f);defer w.Flush()
 w.Write([]string{"category","phrase","passed","seconds","decision","error"})
 total,passed,errors:=0,0,0
 durations:=[]float64{}
 for _,s:=range scenarios{
  for _,phrase:=range s.phrases{
   input:=map[string]any{"state":map[string]any{"draft":map[string]any{}},"booking":map[string]any{"services":[]map[string]string{{"service_id":"watercolor","name":"Акварель"}},"offers":[]any{}}}
   if s.category=="alternative" || s.category=="permanent_update" || s.category=="leave" {
    input["state"]=map[string]any{"request_id":"request-1","draft":map[string]any{"service_id":"watercolor","group_size":2,"budget_minor":600000,"budget_scope":"total","windows":[]any{map[string]any{"weekdays":[]int{5},"earliest_local":"19:00"}}}}
    input["booking"].(map[string]any)["offers"]=[]any{map[string]any{"offer_id":"offer-1","starts_at":"2027-01-08T19:30:00+03:00","seats":2,"total_minor":500000}}
   }
   start:=time.Now()
   d,e:=model.decide(context.Background(),input,nil,phrase)
   elapsed:=time.Since(start).Seconds()
   total++;durations=append(durations,elapsed)
   ok:=e==nil && s.check(d);if ok{passed++}
   detail:="";if e!=nil{errors++;detail=e.Error()}
   raw,_:=json.Marshal(d)
   w.Write([]string{s.category,phrase,strconv.FormatBool(ok),fmt.Sprintf("%.6f",elapsed),string(raw),detail});w.Flush()
   t.Logf("%d/50 %s passed=%v %.2fs",total,s.category,ok,elapsed)
  }
 }
 sort.Float64s(durations);sum:=0.0;for _,v:=range durations{sum+=v}
 report:=map[string]any{"model":name,"total":total,"passed":passed,"api_errors":errors,"accuracy":float64(passed)/float64(total),"mean_seconds":sum/float64(total),"median_seconds":(durations[24]+durations[25])/2,"p95_seconds":durations[47],"mode":"live_model_decisions_synthetic_context"}
 raw,_:=json.MarshalIndent(report,"","  ");if err:=os.WriteFile(filepath.Join(dir,"summary.json"),raw,0600);err!=nil{t.Fatal(err)}
 t.Logf("%s\nReports: %s",raw,dir)
 if passed!=total{t.Errorf("%d decision checks failed; inspect report",total-passed)}
}
