package deliveries

import "testing"

func TestCanTransition(t *testing.T) {
	allowed := [][2]string{
		{StatusPending, StatusAssigned}, {StatusAssigned, StatusAssigned}, {StatusAssigned, StatusPickedUp},
		{StatusPickedUp, StatusInTransit}, {StatusInTransit, StatusDelivered}, {StatusInTransit, StatusFailed},
		{StatusPending, StatusCancelled}, {StatusAssigned, StatusCancelled},
	}
	denied := [][2]string{
		{StatusPickedUp, StatusCancelled}, {StatusInTransit, StatusCancelled}, {StatusPickedUp, StatusAssigned},
		{StatusCancelled, StatusDelivered}, {StatusDelivered, StatusFailed}, {StatusPending, StatusPickedUp},
		{StatusFailed, StatusDelivered},
	}
	for _, p := range allowed {
		if !CanTransition(p[0], p[1]) {
			t.Errorf("deveria permitir %s -> %s", p[0], p[1])
		}
	}
	for _, p := range denied {
		if CanTransition(p[0], p[1]) {
			t.Errorf("não deveria permitir %s -> %s", p[0], p[1])
		}
	}
}
