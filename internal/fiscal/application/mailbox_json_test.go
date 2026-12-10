package application

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestMailboxTransportStateIsPrivate(t *testing.T) {
	box := Mailbox{CommittedContinuation: "secret-transport-cursor"}
	run := MailboxRun{RequestKey: "secret-request-key", StartingContinuation: "secret-start", LeaseToken: uuid.New()}
	entry := MailboxEntry{ContinuationAfter: "secret-entry-cursor"}
	encoded, err := json.Marshal(MailboxDetail{Mailbox: box, Entries: []MailboxEntry{entry}, ActiveRun: &run})
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"secret-transport-cursor", "secret-request-key", "secret-start", "secret-entry-cursor", run.LeaseToken.String()} {
		if strings.Contains(string(encoded), secret) {
			t.Fatalf("private transport state serialized: %s", secret)
		}
	}
}
