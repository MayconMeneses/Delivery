package routing

import (
	"slices"
	"testing"
)

func TestChangesAgainstCurrentRoute(t *testing.T) {
	p := problemWith(1, 4, 5, 11)
	s := mustSolve(t, p)
	var best []string
	for _, st := range s.Routes[0].Stops {
		best = append(best, st.DeliveryID)
	}
	worse := slices.Clone(best)
	slices.Reverse(worse)

	t.Run("sem rota anterior", func(t *testing.T) {
		ch := changes(&p, &s)[0]
		if ch.HadRoute || !slices.Equal(ch.Added, best) || len(ch.Removed) != 0 || ch.Reordered || ch.CurrentCost != nil {
			t.Fatalf("%+v", ch)
		}
	})
	t.Run("mesmas entregas em outra ordem: compara o custo", func(t *testing.T) {
		p.Couriers[0].Current = worse
		ch := changes(&p, &s)[0]
		idx := map[string]int{}
		for i, j := range p.Jobs {
			idx[j.DeliveryID] = i
		}
		var seq []int
		for _, id := range worse {
			seq = append(seq, idx[id])
		}
		_, want, _ := evaluate(&p, 0, seq)
		if !ch.HadRoute || len(ch.Added)+len(ch.Removed) != 0 || !ch.Reordered || ch.CurrentCost == nil ||
			*ch.CurrentCost != want || *ch.CurrentCost < ch.ProposedCost || ch.ProposedCost != s.Metrics.Cost {
			t.Fatalf("%+v (custo vigente esperado %d)", ch, want)
		}
	})
	t.Run("mesma ordem: nada muda e o custo é igual", func(t *testing.T) {
		p.Couriers[0].Current = best
		ch := changes(&p, &s)[0]
		if ch.Reordered || ch.CurrentCost == nil || *ch.CurrentCost != ch.ProposedCost {
			t.Fatalf("%+v", ch)
		}
	})
	t.Run("entregas diferentes: não compara custo", func(t *testing.T) {
		p.Couriers[0].Current = append(slices.Clone(best[1:]), "fora")
		ch := changes(&p, &s)[0]
		if !slices.Equal(ch.Added, best[:1]) || !slices.Equal(ch.Removed, []string{"fora"}) || ch.CurrentCost != nil {
			t.Fatalf("%+v", ch)
		}
	})
}
