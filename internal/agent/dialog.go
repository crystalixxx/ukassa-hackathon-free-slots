package agent

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"

	"freeslot.local/app/internal/platform"
)

// A read-only turn for developing the Booking integration before the LLM is connected.
func offerReplies(ctx context.Context, tools BookingTools, actor platform.Actor, thread string) []Msg {
	result, err := tools.GuestContext(ctx, actor)
	if thread != "" {
		result, _, _ = result.forThread(thread)
	}
	text := "Сейчас нет активных предложений."
	if err != nil {
		text = "Не удалось загрузить предложения. Попробуйте позже."
		var failure *BookingError
		if errors.As(err, &failure) && failure.Status == http.StatusNotImplemented {
			text = "Список предложений пока не подключён."
		}
	}
	if err != nil || len(result.Offers) == 0 {
		return []Msg{{MessageID: rand.Text(), Kind: "text", Role: "agent", Text: text}}
	}
	messages := make([]Msg, 0, len(result.Offers))
	for _, offer := range result.Offers {
		messages = append(messages, Msg{MessageID: rand.Text(), Kind: "offer", Text: "Активное предложение студии.", Offer: &offer})
	}
	return messages
}
