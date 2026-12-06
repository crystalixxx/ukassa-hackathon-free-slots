package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"freeslot.local/app/internal/platform"
)

type Model struct {
	BaseURL, APIKey, Name string
	HTTP                  *http.Client
}

type modelMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func (m Model) decide(ctx context.Context, input any, history []modelMessage, text string) (out decision, resultErr error) {
	started := time.Now()
	defer func() { platform.Observe("llm", started, resultErr) }()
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
	return out, err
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
Если указали только день без ограничения времени, используй 00:00.
Просьба проверить другой день для текущего оффера = search с window и явным лимитом за всю группу, если он указан.
Постоянное изменение пожеланий = draft. При switch передай номер показанного варианта, начиная с 1.
Гость может начать новую заявку после предыдущей брони. В новом черновике уточни недостающие условия.
Просьба изменить уже оформленную бронь не является согласием создать новую заявку.
Не обещай свободные места, запись в очередь, бронь или успешную оплату. Скажи, если действие недоступно.
Никогда не запрашивай реквизиты оплаты.`
