package lai

import (
	"context"
	"time"
)

// Provider é a interface própria para geocodificação externa (seção 14). Módulos de
// negócio não conhecem SDK de fornecedor. Nenhum adaptador real existe ainda: a escolha
// do fornecedor é a decisão D-03 do dono (custo, licença, cache e retenção).
type Provider interface {
	Name() string
	// Search devolve sugestões com Source = "provider". Deve respeitar ctx (prazo).
	Search(ctx context.Context, q Query) ([]Suggestion, error)
}

// Situação do provedor em uma busca, exposta para a tela não esconder indisponibilidade.
const (
	ProviderNotConfigured = "not_configured"
	ProviderNotNeeded     = "not_needed"
	ProviderUsed          = "used"
	ProviderUnavailable   = "unavailable"
)

type ProviderStatus struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

type Result struct {
	Suggestions []Suggestion   `json:"suggestions"`
	NumberHint  string         `json:"number_hint"`
	Provider    ProviderStatus `json:"provider"`
}

// NeedsProvider: a base interna basta quando já há ao menos um resultado forte.
func NeedsProvider(internal []Suggestion) bool {
	for _, s := range internal {
		if s.Strength == "strong" {
			return false
		}
	}
	return true
}

// ProviderTimeout limita a espera pelo fornecedor; a operação manual continua possível.
const ProviderTimeout = 3 * time.Second

// Complete chama o provedor (se houver e se for preciso) e junta as sugestões.
// Deve ser chamada FORA de transação do banco. Falha do provedor não derruba a busca.
func Complete(ctx context.Context, p Provider, q Query, internal []Suggestion) Result {
	r := Result{Suggestions: internal, NumberHint: q.NumberHint}
	switch {
	case p == nil:
		r.Provider = ProviderStatus{Status: ProviderNotConfigured}
		return r
	case !NeedsProvider(internal):
		r.Provider = ProviderStatus{Name: p.Name(), Status: ProviderNotNeeded}
		return r
	}
	ctx, cancel := context.WithTimeout(ctx, ProviderTimeout)
	defer cancel()
	ext, err := p.Search(ctx, q)
	if err != nil {
		r.Provider = ProviderStatus{Name: p.Name(), Status: ProviderUnavailable}
		return r
	}
	for i := range ext {
		ext[i].Kind, ext[i].Source = "provider", "provider"
		if ext[i].Strength == "" {
			ext[i].Strength = "weak"
		}
	}
	room := q.Limit - len(internal)
	if room < 0 {
		room = 0
	}
	if len(ext) > room {
		ext = ext[:room]
	}
	r.Suggestions = append(append([]Suggestion{}, internal...), ext...)
	r.Provider = ProviderStatus{Name: p.Name(), Status: ProviderUsed}
	return r
}
