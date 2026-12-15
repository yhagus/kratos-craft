package biz

import (
	"encoding/json"
	"time"
)

// Mail kinds recorded in the outbox. Each one has embedded templates in
// internal/mail, which rejects any other kind as undeliverable.
const (
	MailVerifyEmail     = "verify_email"
	MailResetPassword   = "reset_password"
	MailPasswordChanged = "password_changed"
)

// MailPayload is the content of a mail outbox event. It is stored only
// encrypted and decrypted just before delivery.
type MailPayload struct {
	To   string `json:"to"`
	Name string `json:"name"`
	// Token is the raw single-use token that kinds with a link put in it.
	Token string `json:"token,omitempty"`
}

// NewMail returns the outbox message for one mail. expiresAt is when its link
// stops working, after which it is never sent; the zero value never expires.
func NewMail(kind string, p MailPayload, expiresAt time.Time) OutboxMessage {
	payload, _ := json.Marshal(p) // A struct of strings always encodes.
	return OutboxMessage{Kind: kind, Payload: payload, ExpiresAt: expiresAt}
}
