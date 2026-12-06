package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

type Model struct {
	BaseURL, APIKey, Name string
	HTTP                  *http.Client
}

type modelMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func (m Model) decide(ctx context.Context, input any, history []modelMessage, text string) (decision, error) {
	var out decision
	data, err := json.Marshal(input)
	if err != nil {
		return out, err
	}
	messages := []modelMessage{{"system", instructions + "\nТекущее состояние и каталог: " + string(data)}}
	messages = append(messages, history...)
	messages = append(messages, modelMessage{"user", text})
	body, err := json.Marshal(map[string]any{
		"model": m.Name, "messages": messages, "max_tokens": 2048,
		"response_format": map[string]string{"type": "json_object"},
	})
	if err != nil {
		return out, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimRight(m.BaseURL, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return out, err
	}
	req.Header.Set("Authorization", "Bearer "+m.APIKey)
	req.Header.Set("Content-Type", "application/json")
	res, err := m.HTTP.Do(req)
	if err != nil {
		return out, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return out, fmt.Errorf("model HTTP %d", res.StatusCode)
	}
	var response struct {
		Choices []struct{ Message modelMessage }
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&response); err != nil {
		return out, err
	}
	if len(response.Choices) == 0 {
		return out, fmt.Errorf("model returned no choices")
	}
	err = json.Unmarshal([]byte(response.Choices[0].Message.Content), &out)
	if err == nil {
		out.applyExplicitPreferences(text)
	}
	return out, err
}

// The model can omit a second answer when the guest answers several questions
// at once. Preserve unambiguous unrestricted calendar windows as one unit.
func (d *decision) applyExplicitPreferences(text string) {
	if d.Action != "draft" {
		return
	}
	normalized := strings.Join(strings.Fields(strings.ToLower(text)), " ")
	if strings.Contains(normalized, "кроме") || strings.Contains(normalized, "только") || strings.Contains(normalized, "но ") || strings.Contains(normalized, "если") || strings.Contains(normalized, "не ") {
		return
	}
	clauses := strings.FieldsFunc(normalized, func(r rune) bool { return strings.ContainsRune(",;.!?\n", r) })
	if len(clauses) == 0 {
		return
	}
	last := strings.TrimSpace(clauses[len(clauses)-1])
	// Only a standalone, unconditional final clause can fill in omitted days.
	if !validWindows(d.Patch.Windows) {
		switch last {
		case "любой день в любое время", "в любой день в любое время", "любой день и любое время", "в любой день и в любое время", "в любой день и время", "любой день и время", "любой день недели в любое время":
			d.Patch.Windows = windowList{{Weekdays: []int{1, 2, 3, 4, 5, 6, 7}, EarliestLocal: "00:00"}}
		}
	}
	for _, phrase := range []string{"любые бабки", "бюджет без ограничений", "без ограничения по цене", "любая цена"} {
		if last == phrase || (len(clauses) == 1 && strings.HasSuffix(last, " "+phrase) && !strings.Contains(last, " до ")) {
			d.Patch.BudgetScope = "unlimited"
			d.Patch.BudgetMinor = 0
			break
		}
	}
}

const instructions = `Ты помощник записи студии. Верни один JSON-объект.
Действия: reply (краткий ответ), draft (частичное обновление заявки),
search (проверить альтернативу, сохранив текущий оффер), switch (гость явно выбрал ранее предложенный вариант),
decline (отказ от конкретной даты), leave (гость явно просит полностью выйти из листа ожидания), payment (вопрос о счёте или оплате).
Поля: action, reply, patch, window, budget_total_minor, option, offer_id.
Для decline передай offer_id из booking.offers, соответствующий отклонённой дате. Если дата неоднозначна, уточни её через reply.
Просьба проверить другую дату сама по себе не означает отказ. При decline остальные условия заявки сохраняются.
patch допускает service_id (только из каталога), group_size, windows,
budget_minor (копейки) и budget_scope (total или per_person).
Указывай только поля, которые сообщил или изменил гость. Для суммы без единицы расчёта не заполняй budget_scope.
Окно: {"weekdays":[1,2,3,4,5],"earliest_local":"19:00"}. Понедельник 1, воскресенье 7.
patch.windows всегда массив окон, поле window для search — одно окно.
Пример: {"action":"draft","patch":{"service_id":"id-из-каталога","group_size":2,"windows":[{"weekdays":[1,2,3,4,5],"earliest_local":"19:00"}],"budget_minor":600000}}.
Если state.awaiting = "budget_scope" и гость уточнил «за двоих», верни {"action":"draft","patch":{"budget_scope":"total"}}.
Если указали только день без ограничения времени, используй 00:00. «В любой день в любое время» — windows=[{"weekdays":[1,2,3,4,5,6,7],"earliest_local":"00:00"}]. Извлекай все условия из реплики, в том числе если гость ответил сразу на несколько вопросов.
Просьба проверить другой день для текущего оффера = search с window и явным лимитом за всю группу, если он указан.
Постоянное изменение пожеланий = draft. При switch передай номер показанного варианта, начиная с 1.
Если thread.service_id пустой, гость начинает новую заявку свободным сообщением. Узнавай занятие из каталога по смыслу, в том числе по разговорному названию. Если гость только описал время, компанию или бюджет, либо занятие неизвестно или неоднозначно, верни draft со всеми явно названными условиями и опусти service_id. При вопросе о доступных занятиях перечисли их через reply. Не выбирай услугу по умолчанию.
Каждая thread посвящена одному занятию. Если гость хочет другое занятие из каталога, верни draft с его service_id. Поле relation="add" только при явном «ещё», «тоже» или выборе оставить обе заявки, "replace" только при явном «вместо» или «замени», иначе опусти relation. В patch передавай исключительно явно высказанные условия новой заявки: не переноси бюджет, количество и дни из предыдущей. Если есть state.pending_service и гость отвечает на вопрос о выборе, используй сохранённый patch.
«Любая цена», «любые бабки», «без лимита» означают patch.budget_scope="unlimited" без числовой суммы. «Только бесплатно» означает budget_scope="free". Для search при явном снятии лимита верни patch.budget_scope="unlimited". Не выводи произвольный числовой потолок.
Гость может начать новую заявку после предыдущей брони. В новом черновике уточни недостающие условия.
Просьба изменить уже оформленную бронь не является согласием создать новую заявку.
Не обещай свободные места, запись в очередь, бронь или успешную оплату. Скажи, если действие недоступно.
Никогда не запрашивай реквизиты оплаты.`
