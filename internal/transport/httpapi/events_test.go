package httpapi

import "testing"

func TestSubscriptionScopes(t *testing.T) {
	var bus subscriptions
	board, stopBoard := bus.subscribe("")
	defer stopBoard()
	card, stop := bus.subscribe("one")
	other, stopOther := bus.subscribe("two")
	defer stopOther()
	bus.changed("one", true)
	if len(board) != 0 || len(card) != 1 || len(other) != 0 {
		t.Fatal("discussion must only refresh its own card")
	}
	bus.changed("one", false)
	bus.changed("one", false)
	if len(board) != 1 || len(card) != 1 || len(other) != 0 {
		t.Fatal("review must refresh card and registry, coalescing bursts")
	}
	stop()
	<-card
	bus.changed("one", true)
	if len(card) != 0 {
		t.Fatal("closed subscription received an event")
	}
}
