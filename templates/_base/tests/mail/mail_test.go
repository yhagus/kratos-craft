package mail_test

import "testing"

// TestMail runs every mail scenario against one database, Redis and Mailpit,
// one group at a time because some of them stop or break a shared server.
// Each group runs its own API and worker processes and its own accounts.
func TestMail(t *testing.T) {
	s := setup(t)
	t.Run("outbox", func(t *testing.T) { testOutbox(t, s) })
	t.Run("delivery", func(t *testing.T) { testDelivery(t, s) })
	t.Run("registration", func(t *testing.T) { testRegistration(t, s) })
	t.Run("password recovery", func(t *testing.T) { testPasswordRecovery(t, s) })
	t.Run("audit", func(t *testing.T) { testAudit(t, s) })
}
