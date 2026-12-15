// Package live distribui avisos de mudança em tempo real (§17).
//
// Os avisos nascem no banco: um gatilho em app.audit_log chama pg_notify no canal delivery_events,
// e o PostgreSQL só entrega depois do commit. O Hub escuta esse canal numa conexão própria e repassa
// cada aviso às conexões do mesmo estabelecimento. Avisos levam só ids; quem recebe busca os dados pela
// API. Perder avisos é tolerado: depois de reconectar ao banco, o Hub manda "resync" a todos.
package live

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
)

const Channel = "delivery_events"

// Event é o aviso como sai do gatilho (migração 00010).
type Event struct {
	V        int       `json:"v"`
	ID       int64     `json:"id,omitempty"`
	Tenant   string    `json:"tenant,omitempty"`
	Type     string    `json:"type"`
	Entity   string    `json:"entity,omitempty"`
	EntityID string    `json:"entity_id,omitempty"`
	Couriers []string  `json:"couriers,omitempty"`
	At       time.Time `json:"at,omitzero"`
}

// Wire é o que o cliente recebe: sem o estabelecimento e sem os entregadores envolvidos.
type Wire struct {
	V        int       `json:"v"`
	ID       int64     `json:"id,omitempty"`
	Type     string    `json:"type"`
	Entity   string    `json:"entity,omitempty"`
	EntityID string    `json:"entity_id,omitempty"`
	At       time.Time `json:"at,omitzero"`
}

var (
	Resync = Wire{V: 1, Type: "resync"}
	Ping   = Wire{V: 1, Type: "ping"}
)

// ErrTooMany: a mesma pessoa já tem conexões demais abertas.
var ErrTooMany = errors.New("conexões de tempo real demais para este usuário")

const (
	buffer      = 64 // avisos pendentes por conexão antes de desconectá-la
	maxPerUser  = 5
	maxBackoff  = 30 * time.Second
	firstBackof = 500 * time.Millisecond
)

// Sub é uma conexão inscrita. C fecha quando o Hub a descarta (cliente lento ou Hub encerrado).
type Sub struct {
	C       chan Wire
	tenant  string
	user    string
	courier string // vazio = equipe da loja (vê todo o estabelecimento)
	closed  bool
}

type Hub struct {
	mu        sync.Mutex
	subs      map[*Sub]struct{}
	Log       *slog.Logger
	listening atomic.Bool
}

// Listening diz se a escuta do banco está ativa agora.
func (h *Hub) Listening() bool { return h.listening.Load() }

func NewHub(log *slog.Logger) *Hub {
	if log == nil {
		log = slog.Default()
	}
	return &Hub{subs: map[*Sub]struct{}{}, Log: log}
}

// Subscribe inscreve uma conexão. courierID vazio = equipe da loja.
func (h *Hub) Subscribe(tenant, user, courierID string) (*Sub, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for s := range h.subs {
		if s.user == user && s.tenant == tenant {
			n++
		}
	}
	if n >= maxPerUser {
		return nil, ErrTooMany
	}
	s := &Sub{C: make(chan Wire, buffer), tenant: tenant, user: user, courier: courierID}
	h.subs[s] = struct{}{}
	return s, nil
}

func (h *Hub) Unsubscribe(s *Sub) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.drop(s)
}

func (h *Hub) drop(s *Sub) {
	if _, ok := h.subs[s]; !ok {
		return
	}
	delete(h.subs, s)
	if !s.closed {
		s.closed = true
		close(s.C)
	}
}

// wants diz se a conexão deve receber o aviso. O estabelecimento vem sempre da sessão.
func (s *Sub) wants(e Event) bool {
	if e.Tenant != s.tenant {
		return false
	}
	if s.courier == "" {
		return true
	}
	// Entregador: só entregas em que aparece (antes ou depois) e mudanças de plano de rota.
	return e.Entity == "route_plan" || slices.Contains(e.Couriers, s.courier)
}

// Publish entrega o aviso às conexões interessadas sem nunca esperar por nenhuma delas.
func (h *Hub) Publish(e Event) {
	w := Wire{V: 1, ID: e.ID, Type: e.Type, Entity: e.Entity, EntityID: e.EntityID, At: e.At}
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs {
		if s.wants(e) {
			h.send(s, w)
		}
	}
}

// Broadcast manda a mesma mensagem a todos (ex.: resync).
func (h *Hub) Broadcast(w Wire) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs {
		h.send(s, w)
	}
}

func (h *Hub) send(s *Sub, w Wire) {
	select {
	case s.C <- w:
	default:
		// Cliente lento: desconecta; ele recebe resync ao voltar.
		h.drop(s)
	}
}

// Close descarta todas as conexões.
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs {
		h.drop(s)
	}
}

// Listen escuta o banco até ctx terminar, reconectando com espera crescente.
// connect abre uma conexão própria (fora do pool: LISTEN prende a conexão).
func (h *Hub) Listen(ctx context.Context, connect func(context.Context) (*pgx.Conn, error)) {
	wait := firstBackof
	first := true
	for ctx.Err() == nil {
		err := h.listenOnce(ctx, connect, func() {
			if !first {
				// Avisos podem ter se perdido enquanto a escuta estava fora.
				h.Broadcast(Resync)
			}
			first = false
			wait = firstBackof
		})
		if ctx.Err() != nil {
			return
		}
		h.Log.Warn("tempo real: escuta do banco caiu", "err", err, "nova_tentativa_em", wait.String())
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(wait*2, maxBackoff)
	}
}

func (h *Hub) listenOnce(ctx context.Context, connect func(context.Context) (*pgx.Conn, error), ready func()) error {
	conn, err := connect(ctx)
	if err != nil {
		return err
	}
	defer conn.Close(context.Background())
	if _, err := conn.Exec(ctx, "LISTEN "+Channel); err != nil {
		return err
	}
	ready()
	h.listening.Store(true)
	defer h.listening.Store(false)
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return err
		}
		var e Event
		if err := json.Unmarshal([]byte(n.Payload), &e); err != nil || e.Tenant == "" {
			h.Log.Warn("tempo real: aviso inválido ignorado", "err", err)
			continue
		}
		h.Publish(e)
	}
}
