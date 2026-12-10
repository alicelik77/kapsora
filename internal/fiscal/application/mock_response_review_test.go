package application_test

import (
	"testing"

	fiscal "github.com/celikbros/kapsora/internal/fiscal/application"
	"github.com/celikbros/kapsora/internal/fiscal/mock"
	"github.com/celikbros/kapsora/internal/platform/outbox"
)

// A transient database outage before the worker can load an approved response
// must leave the identity-only outbox event retryable. There is no durable
// receipt at this point, so permanent classification would lose the send.
func TestMockResponseSnapshotDatabaseOutageIsRetryable(t *testing.T) {
	p := xmlPilot(t, []byte(xmlFixture))
	svc, err := fiscal.NewMockResponseService(p.inbox, &mock.ResponseAdapter{Pool: p.h.App}, nil, func() bool { return true }, nil)
	if err != nil {
		t.Fatal(err)
	}
	p.h.App.Close()
	err = svc.DispatchMockResponse(t.Context(), p.rc.TenantID, p.item.ID)
	if outbox.KindOf(err) != outbox.KindTransient {
		t.Fatalf("database outage dead-lettered approved response: kind=%s err=%v", outbox.KindOf(err), err)
	}
}
