package routing

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"
)

const testToken = "token-ficticio-so-para-os-testes-0123456789"

func fakeService(t *testing.T, h http.HandlerFunc) *Remote {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	r, err := NewRemote(srv.URL, testToken)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestNewRemoteRejectsBadConfig(t *testing.T) {
	for _, u := range []string{"", "localhost:8091", "ftp://x", "http://"} {
		if _, err := NewRemote(u, testToken); err == nil {
			t.Errorf("aceitou %q", u)
		}
	}
	if _, err := NewRemote("http://localhost:1", "curto"); err == nil {
		t.Error("aceitou segredo curto")
	}
}

func TestRemoteSendsOnlyWhatIsNeeded(t *testing.T) {
	var body, auth string
	r := fakeService(t, func(w http.ResponseWriter, req *http.Request) {
		b, _ := io.ReadAll(req.Body)
		body, auth = string(b), req.Header.Get("Authorization")
		w.WriteHeader(500)
	})
	p := problemWith(1, 2, 5, 1)
	p.Jobs[0].OrderID = "segredo-do-pedido"
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := r.Solve(ctx, p); err == nil {
		t.Fatal("500 virou sucesso")
	}
	if auth != "Bearer "+testToken {
		t.Error("sem o segredo")
	}
	for _, leak := range []string{"lat", "lng", "segredo-do-pedido", "order_id", "version\":0", "open_delivery"} {
		if strings.Contains(body, leak) {
			t.Errorf("enviou %q", leak)
		}
	}
	var in remoteRequest
	if json.Unmarshal([]byte(body), &in); in.Params.BudgetMS < 1000 || in.Params.BudgetMS > 1700 {
		t.Errorf("orçamento %d ms não desconta a margem", in.Params.BudgetMS)
	}
}

func TestRemoteDoesNotFollowRedirect(t *testing.T) {
	hit := false
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hit = true }))
	defer other.Close()
	r := fakeService(t, func(w http.ResponseWriter, req *http.Request) { http.Redirect(w, req, other.URL, 307) })
	if _, err := r.Solve(context.Background(), problemWith(1, 2, 5, 1)); err == nil || hit {
		t.Fatal("seguiu o redirecionamento")
	}
}

// O motor externo nunca derruba o planejamento: falhou, atrasou ou mentiu, vale a referência.
func TestBestOfSurvivesBadEngine(t *testing.T) {
	good := func(p Problem) Solution {
		s, _ := Heuristic{}.Solve(context.Background(), p)
		s.Engine = "externo"
		return s
	}
	cases := map[string]fakeSolver{
		"erro":  func(context.Context, Problem) (Solution, error) { return Solution{}, errors.New("fora do ar") },
		"vazia": func(context.Context, Problem) (Solution, error) { return Solution{}, nil },
		"lento": func(context.Context, Problem) (Solution, error) { time.Sleep(time.Second); return Solution{}, nil },
		"distância mentirosa": func(_ context.Context, p Problem) (Solution, error) {
			s := good(p)
			s.Routes[0].DistanceM = 1
			return s, nil
		},
		"some com entrega": func(_ context.Context, p Problem) (Solution, error) {
			s := good(p)
			s.Routes[0].Stops = s.Routes[0].Stops[1:]
			return s, nil
		},
		"outra execução": func(_ context.Context, p Problem) (Solution, error) {
			s := good(p)
			s.RunID = "x"
			return s, nil
		},
		"deixa entrega de fora à toa": func(_ context.Context, p Problem) (Solution, error) {
			s := good(p)
			s.Routes, s.Unallocated, s.Status = nil, nil, SolverPartial
			for _, j := range p.Jobs {
				s.Unallocated = append(s.Unallocated, Unallocated{j.DeliveryID, ReasonNoPath})
			}
			return s, nil
		},
	}
	for name, engine := range cases {
		t.Run(name, func(t *testing.T) {
			pl := NewPlanner()
			pl.Solver, pl.Budget = BestOf{Primary: engine, Reference: Heuristic{}}, 200*time.Millisecond
			p := problemWith(2, 4, 5, 1)
			start := time.Now()
			s, err := pl.Run(context.Background(), "t", &p)
			if err != nil || s.Status != SolverFeasible || s.Engine != heuristicName {
				t.Fatalf("%v %s %s", err, s.Status, s.Engine)
			}
			if time.Since(start) > 700*time.Millisecond {
				t.Fatal("passou do orçamento")
			}
		})
	}
	t.Run("resposta boa é usada", func(t *testing.T) {
		p := problemWith(2, 4, 5, 1)
		b := BestOf{Primary: fakeSolver(func(_ context.Context, p Problem) (Solution, error) { return good(p), nil }), Reference: Heuristic{}}
		if s, err := b.Solve(context.Background(), p); err != nil || s.Engine != "externo" || s.Metrics.Cost == 0 {
			t.Fatalf("%v %+v", err, s)
		}
	})
	t.Run("referência falhou, principal segura", func(t *testing.T) {
		p := problemWith(2, 4, 5, 1)
		b := BestOf{Primary: Heuristic{}, Reference: fakeSolver(func(context.Context, Problem) (Solution, error) { return Solution{}, errors.New("x") })}
		if s, err := b.Solve(context.Background(), p); err != nil || s.Status != SolverFeasible {
			t.Fatalf("%v %+v", err, s)
		}
	})
}

// realService sobe o serviço Python de verdade. Sem o ambiente instalado, o teste é pulado
// (ou falha, com DELIVERY_REQUIRE_SOLVER=1).
func realService(t *testing.T) *Remote {
	t.Helper()
	// Motor já no ar (ex.: o contêiner com limites de CPU e memória). Token pelo ambiente.
	if url := os.Getenv("DELIVERY_TEST_SOLVER_URL"); url != "" {
		r, err := NewRemote(url, os.Getenv("DELIVERY_SOLVER_TOKEN"))
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	dir, _ := filepath.Abs("../../../solver")
	py := filepath.Join(dir, ".venv", "bin", "python")
	if runtime.GOOS == "windows" {
		py = filepath.Join(dir, ".venv", "Scripts", "python.exe")
	}
	if _, err := os.Stat(py); err != nil {
		if os.Getenv("DELIVERY_REQUIRE_SOLVER") == "1" {
			t.Fatal("serviço de rotas não instalado")
		}
		t.Skip("serviço de rotas não instalado (solver/.venv)")
	}
	cmd := exec.Command(py, "-m", "route_solver")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "DELIVERY_SOLVER_TOKEN="+testToken, "DELIVERY_SOLVER_PORT=0")
	cmd.Stderr = os.Stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if runtime.GOOS == "windows" { // leva junto os processos de cálculo
			_ = exec.Command("taskkill", "/T", "/F", "/PID", itoa(cmd.Process.Pid)).Run()
		}
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	buf := make([]byte, 512)
	n, _ := out.Read(buf)
	addr := regexp.MustCompile(`127\.0\.0\.1:\d+`).FindString(string(buf[:n]))
	if addr == "" {
		t.Fatalf("não subiu: %q", buf[:n])
	}
	r, err := NewRemote("http://"+addr, testToken)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// Contrato de ponta a ponta com o motor real e comparação com a referência.
func TestRealEngineAgainstReference(t *testing.T) {
	r := realService(t)
	var better, equal, worse int
	var sum, sumRef int64
	for _, size := range []struct{ couriers, jobs int }{{1, 5}, {2, 8}, {4, 18}, {8, 40}} {
		for seed := int64(1); seed <= 4; seed++ {
			p := problemWith(size.couriers, size.jobs, 5, seed)
			p.Jobs[0].FixedCourierID = p.Couriers[0].ID
			p.Jobs[1].Priority = 2
			p.Params.ReturnToOrigin = seed%2 == 0
			ctx, cancel := context.WithTimeout(context.Background(), defaultBudget)
			s, err := r.Solve(ctx, p)
			cancel()
			if err != nil {
				t.Fatal(err)
			}
			if err := errors.Join(CheckStructure(&p, &s), CheckNumbers(&p, &s)); err != nil {
				t.Fatalf("%+v: %v", size, err)
			}
			v, _ := score(&p, &s)
			ref, _ := Heuristic{}.Solve(context.Background(), p)
			rv, _ := score(&p, &ref)
			sum, sumRef = sum+v.route, sumRef+rv.route
			switch {
			case v.less(rv):
				better++
			case rv.less(v):
				worse++
				t.Logf("pior que a referência: %+v semente %d: %+v contra %+v", size, seed, v, rv)
			default:
				equal++
			}
		}
	}
	t.Logf("OR-Tools: melhor %d, igual %d, pior %d; custo somado %.2f%% da referência", better, equal, worse, 100*float64(sum)/float64(sumRef))
	if worse > 2 {
		t.Error("OR-Tools perdeu para a referência em mais de 2 de 16 casos")
	}

	t.Run("tamanho máximo dentro do orçamento", func(t *testing.T) {
		pl := NewPlanner()
		pl.Solver = BestOf{Primary: r, Reference: Heuristic{}}
		p := problemWith(maxCouriers, maxJobs, defaultStops, 9)
		start := time.Now()
		s, err := pl.Run(context.Background(), "t", &p)
		if err != nil || s.Status != SolverFeasible || time.Since(start) > pl.Budget+time.Second {
			t.Fatalf("%v %s %v", err, s.Status, time.Since(start))
		}
		t.Logf("motor %s, %d ms, custo %d (inserção simples %d)", s.Engine, s.Metrics.ElapsedMS, s.Metrics.Cost, s.Metrics.BaselineCost)
	})
}
