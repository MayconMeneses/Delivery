package routing

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"time"
)

const (
	remoteMargin   = 300 * time.Millisecond // rede e conversão, descontados do orçamento do motor
	remoteMaxReply = 1 << 20
	minTokenLen    = 32
)

// Remote chama o serviço interno de rotas (OR-Tools). A resposta não é confiável por si:
// quem usa precisa validar com CheckStructure e CheckNumbers.
type Remote struct {
	url, token string
	client     *http.Client
}

func NewRemote(base, token string) (*Remote, error) {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, fmt.Errorf("endereço do motor de rotas inválido")
	}
	if len(token) < minTokenLen {
		return nil, fmt.Errorf("o segredo do motor de rotas precisa de %d caracteres ou mais", minTokenLen)
	}
	return &Remote{url: u.JoinPath("/v1/solve").String(), token: token, client: &http.Client{
		// Sem proxy nem redirecionamento: o segredo só vai para o endereço configurado.
		Transport:     &http.Transport{MaxIdleConns: maxParallel, ResponseHeaderTimeout: 30 * time.Second},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

// O pedido leva só o necessário ao cálculo: sem coordenadas, pedidos ou versões.
type remoteCourier struct {
	ID       string `json:"id"`
	Profile  string `json:"profile"`
	MaxStops int    `json:"max_stops"`
}

type remoteJob struct {
	DeliveryID     string `json:"delivery_id"`
	Priority       int64  `json:"priority"`
	FixedCourierID string `json:"fixed_courier_id"`
}

type remoteRequest struct {
	ContractVersion string          `json:"contract_version"`
	RunID           string          `json:"run_id"`
	Couriers        []remoteCourier `json:"couriers"`
	Jobs            []remoteJob     `json:"jobs"`
	Matrix          Matrix          `json:"matrix"`
	Params          Params          `json:"params"`
}

func (r *Remote) Solve(ctx context.Context, p Problem) (Solution, error) {
	in := remoteRequest{ContractVersion: p.ContractVersion, RunID: p.RunID, Matrix: p.Matrix, Params: p.Params}
	if end, ok := ctx.Deadline(); ok {
		in.Params.BudgetMS = max(1, (time.Until(end) - remoteMargin).Milliseconds())
	}
	for _, c := range p.Couriers {
		in.Couriers = append(in.Couriers, remoteCourier{c.ID, c.Profile, c.MaxStops})
	}
	for _, j := range p.Jobs {
		in.Jobs = append(in.Jobs, remoteJob{j.DeliveryID, j.Priority, j.FixedCourierID})
	}
	body, err := json.Marshal(in)
	if err != nil {
		return Solution{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.url, bytes.NewReader(body))
	if err != nil {
		return Solution{}, err
	}
	req.Header.Set("Authorization", "Bearer "+r.token)
	req.Header.Set("Content-Type", "application/json")
	res, err := r.client.Do(req)
	if err != nil {
		return Solution{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return Solution{}, fmt.Errorf("motor de rotas respondeu %d", res.StatusCode)
	}
	var out Solution
	if err := json.NewDecoder(io.LimitReader(res.Body, remoteMaxReply)).Decode(&out); err != nil {
		return Solution{}, fmt.Errorf("resposta do motor de rotas: %w", err)
	}
	if out.Engine == "" || len(out.Engine) > 64 || len(out.EngineVersion) > 64 {
		return Solution{}, fmt.Errorf("motor de rotas sem identificação")
	}
	return out, nil
}

// BestOf roda o motor principal e a referência ao mesmo tempo e fica com a melhor solução
// válida. Se o principal falha, atrasa ou erra a conta, a referência segura a operação.
type BestOf struct {
	Primary, Reference Solver
	Log                *slog.Logger
}

func (b BestOf) Solve(ctx context.Context, p Problem) (Solution, error) {
	type answer struct {
		s   Solution
		err error
	}
	ch := make(chan answer, 1)
	go func() {
		s, err := b.Primary.Solve(ctx, p)
		ch <- answer{s, err}
	}()
	ref, refErr := b.Reference.Solve(ctx, p)
	refCost, refOK := score(&p, &ref)
	refOK = refOK && refErr == nil

	var got answer
	select {
	case got = <-ch:
	case <-ctx.Done():
		select { // a resposta pode ter chegado junto com o fim do prazo
		case got = <-ch:
		default:
			got.err = ctx.Err()
		}
	}
	cost, ok := score(&p, &got.s)
	if got.err == nil && !ok {
		got.err = fmt.Errorf("solução inválida (%s)", got.s.Status)
	}
	if got.err != nil {
		if b.Log != nil {
			b.Log.Warn("motor de rotas indisponível; usando a referência", "run_id", p.RunID, "err", got.err)
		}
		return ref, refErr
	}
	if refOK && refCost.less(cost) {
		return ref, nil
	}
	got.s.Metrics = Metrics{Cost: cost.route, BaselineCost: ref.Metrics.BaselineCost, TimeLimitHit: got.s.Metrics.TimeLimitHit}
	return got.s, nil
}

// value ordena soluções: primeiro o que ficou de fora (pesado pela prioridade), depois o custo.
type value struct{ left, route int64 }

func (a value) less(b value) bool {
	return a.left < b.left || (a.left == b.left && a.route < b.route)
}

// score valida a solução e recalcula o custo com a nossa conta.
func score(p *Problem, s *Solution) (v value, ok bool) {
	if CheckStructure(p, s) != nil || CheckNumbers(p, s) != nil {
		return v, false
	}
	idx, cidx := map[string]int{}, map[string]int{}
	for i, j := range p.Jobs {
		idx[j.DeliveryID] = i
	}
	for i, c := range p.Couriers {
		cidx[c.ID] = i
	}
	for _, r := range s.Routes {
		seq := make([]int, 0, len(r.Stops))
		for _, st := range r.Stops {
			seq = append(seq, idx[st.DeliveryID])
		}
		_, c, ok := evaluate(p, cidx[r.CourierID], seq)
		if !ok {
			return v, false
		}
		v.route += c
	}
	for _, u := range s.Unallocated {
		v.left += 1 + p.Jobs[idx[u.DeliveryID]].Priority
	}
	return v, true
}
