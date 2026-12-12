package views_test

import (
	"testing"

	"github.com/polesen/datacow/internal/tui/keys"
	"github.com/polesen/datacow/internal/tui/style"
	"github.com/polesen/datacow/internal/tui/views"
)

func TestDatasourceListModel_CancelledClearsConnecting(t *testing.T) {
	m := views.NewDatasourceListModel(style.New(true), keys.Default(), testDatasources)

	m, _ = m.Update(views.DatasourceConnectingMsg{Name: "staging"})
	if got := m.Status("staging"); got != views.StatusConnecting {
		t.Fatalf("status = %v, want connecting", got)
	}

	m, _ = m.Update(views.DatasourceCancelledMsg{Name: "staging"})
	if got := m.Status("staging"); got != views.StatusDisconnected {
		t.Fatalf("status after cancel = %v, want disconnected", got)
	}
}
