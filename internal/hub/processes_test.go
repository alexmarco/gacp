package hub

import (
	"strings"
	"testing"

	"github.com/alexmarco/gacp/internal/gitx"
	"github.com/alexmarco/gacp/internal/protocol"
)

// processCount records the git processes the client starts.
type processCount struct {
	total    int
	network  int
	commands []string
}

// countProcesses runs operation and counts the git processes it starts, and
// how many of them reach the hub.
func countProcesses(t *testing.T, operation func()) processCount {
	t.Helper()
	var count processCount
	gitx.CommandHook = func(args []string) {
		count.total++
		count.commands = append(count.commands, args[0])
		switch args[0] {
		case "fetch", "push", "ls-remote":
			count.network++
		}
	}
	defer func() { gitx.CommandHook = nil }()
	operation()
	t.Logf("%d git processes, %d on the network: %s", count.total, count.network, strings.Join(count.commands, ", "))
	return count
}

func TestSyncWithoutChangesIsOneRoundTrip(t *testing.T) {
	h := newTestHub(t)
	h.register(active("alex"), active("bob"))
	alex, bob := h.newClient("alex"), h.newClient("bob")
	send(t, alex, protocol.Message{To: []string{"bob"}})
	syncOK(t, bob)

	count := countProcesses(t, func() { syncOK(t, bob) })
	if count.network != 1 || count.total > 2 {
		t.Errorf("a sync without changes started %d git processes (%s), %d of them on the network; want ls-remote and for-each-ref only",
			count.total, strings.Join(count.commands, ", "), count.network)
	}
}

func TestSendProcessBudget(t *testing.T) {
	h := newTestHub(t)
	h.register(active("alex"), active("bob"))
	alex := h.newClient("alex")
	send(t, alex, protocol.Message{To: []string{"bob"}})

	// ls-remote and push on the network; locally one ref listing, one
	// rotation check, one ancestry check and the commit itself.
	count := countProcesses(t, func() { send(t, alex, protocol.Message{To: []string{"bob"}}) })
	if count.network != 2 || count.total > 11 {
		t.Errorf("a send started %d git processes (%s), %d of them on the network; want at most 11, 2 on the network",
			count.total, strings.Join(count.commands, ", "), count.network)
	}
}

func TestSyncWithChangesFetchesOnce(t *testing.T) {
	h := newTestHub(t)
	h.register(active("alex"), active("bob"))
	alex, bob := h.newClient("alex"), h.newClient("bob")
	syncOK(t, bob)
	send(t, alex, protocol.Message{To: []string{"bob"}})

	count := countProcesses(t, func() {
		if result := syncOK(t, bob); result.Delivered != 1 {
			t.Errorf("delivered %d messages, want 1", result.Delivered)
		}
	})
	if count.network != 2 {
		t.Errorf("a sync with changes made %d network operations (%s); want ls-remote and one fetch",
			count.network, strings.Join(count.commands, ", "))
	}
}
