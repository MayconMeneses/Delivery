// Package routing propõe e aplica rotas de entrega (seções 15 e 16 da diretriz).
//
// Três passos separados:
//  1. Snapshot: retrato da operação (leitura no banco, transação curta);
//  2. Planner.Run: cálculo, FORA de transação, por um Solver substituível;
//  3. Store e Apply: grava a proposta e, por comando humano, aplica de forma atômica,
//     revalidando tudo. Se algo mudou desde o retrato, a proposta inteira é recusada.
//
// O motor só recebe ids, coordenadas, versões e limites: nada de nome, telefone ou endereço.
package routing

// ContractVersion identifica o formato trocado com o motor de cálculo.
// v2: entregador em rota, com ponto de partida próprio na matriz.
const ContractVersion = "routing.v2"

// Situação do cálculo. "Inviável comprovado" não existe aqui de propósito: o motor
// heurístico não prova inviabilidade, só informa o que não conseguiu alocar.
const (
	SolverFeasible  = "feasible"
	SolverPartial   = "partial"
	SolverTimeout   = "timeout_no_solution"
	SolverInvalid   = "invalid_solution"
	SolverFailed    = "engine_failed"
	SolverNoCourier = "no_courier"
	SolverNothing   = "nothing_to_plan"
)

// Motivos de uma entrega ficar fora da proposta.
const (
	ReasonNoLocation         = "no_location"
	ReasonNotReady           = "not_ready"
	ReasonCourierUnavailable = "courier_unavailable"
	ReasonCourierOnRoute     = "courier_on_route"
	ReasonNoCourier          = "no_courier"
	ReasonNoCapacity         = "no_capacity"
	ReasonNoPath             = "no_path"
	ReasonNotCalculated      = "not_calculated"
)

// Valores especiais da matriz: distintos de zero, que é uma medida válida.
const (
	Unreachable int64 = -1
	Missing     int64 = -2
)

type Point struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

// Job é uma entrega a encaixar. FixedCourierID: já atribuída, o motor não pode trocá-la.
// Carried: já coletada, em poder do entregador (custódia); só muda de lugar na sequência.
type Job struct {
	DeliveryID      string `json:"delivery_id"`
	OrderID         string `json:"order_id"`
	DeliveryVersion int32  `json:"delivery_version"`
	OrderVersion    int32  `json:"order_version"`
	Location        Point  `json:"location"`
	Priority        int64  `json:"priority"`
	FixedCourierID  string `json:"fixed_courier_id"`
	Carried         bool   `json:"carried"`
}

// Held é uma entrega em aberto com o entregador, na versão do retrato.
type Held struct {
	DeliveryID string `json:"delivery_id"`
	Version    int32  `json:"version"`
}

// De onde a rota de quem já está na rua começa: posição real (D-09) ou estimada.
const (
	StartOrigin        = "origin"         // ainda no estabelecimento
	StartInExecution   = "in_execution"   // indo para a entrega congelada
	StartLastDelivered = "last_delivered" // na última entrega concluída
	StartLive          = "live"           // posição real enviada pelo celular há menos de 2 min (D-09)
)

type Courier struct {
	ID       string `json:"id"`
	Profile  string `json:"profile"`
	MaxStops int    `json:"max_stops"`
	// Open: entregas em aberto com ele no retrato (inclui as que não estão prontas).
	Open []Held `json:"open"`
	// OnRoute: já tem entrega coletada. Não recebe pedido novo (exigiria voltar para coletar).
	OnRoute bool `json:"on_route"`
	// StartNode: nó da matriz onde a rota começa (0 = origem); Start diz de onde veio.
	StartNode int    `json:"start_node"`
	Start     string `json:"start,omitempty"`
	// Frozen: entregas a caminho (paradas em execução), na ordem de saída. Ficam à frente.
	Frozen []Held `json:"frozen,omitempty"`
	// Current: entregas em aberto da rota vigente, na ordem dela. Só para comparar com a
	// proposta; não vai para o motor.
	Current []string `json:"current,omitempty"`
}

// Matrix: nó 0 é a origem; o nó i+1 é o job i; depois, os pontos de partida de Problem.Starts.
// Não é necessariamente simétrica.
type Matrix struct {
	Method    string               `json:"method"`
	DistanceM [][]int64            `json:"distance_m,omitempty"` // metros
	DurationS map[string][][]int64 `json:"duration_s,omitempty"` // segundos, por perfil de veículo
}

type Params struct {
	MaxStopsPerCourier int   `json:"max_stops_per_courier"`
	ServiceS           int64 `json:"service_s"`     // tempo parado em cada porta
	CourierUseS        int64 `json:"courier_use_s"` // penalidade por acionar mais um entregador
	ReturnToOrigin     bool  `json:"return_to_origin"`
	BudgetMS           int64 `json:"budget_ms"`
}

type Unallocated struct {
	DeliveryID string `json:"delivery_id"`
	Reason     string `json:"reason"`
}

// Problem é a entrada do motor.
type Problem struct {
	ContractVersion string        `json:"contract_version"`
	RunID           string        `json:"run_id"`
	Origin          Point         `json:"origin"`
	OriginVersion   int32         `json:"origin_version"`
	Couriers        []Courier     `json:"couriers"`
	Jobs            []Job         `json:"jobs"`
	Starts          []Point       `json:"starts"`   // partidas estimadas: nó 1+len(Jobs)+k
	Excluded        []Unallocated `json:"excluded"` // fora do cálculo, com motivo verificado
	Matrix          Matrix        `json:"matrix"`
	Params          Params        `json:"params"`
}

type Stop struct {
	DeliveryID string `json:"delivery_id"`
	LegM       int64  `json:"leg_m"`
	ArrivalS   int64  `json:"arrival_s"` // segundos desde a saída
}

type Route struct {
	CourierID string `json:"courier_id"`
	Stops     []Stop `json:"stops"`
	DistanceM int64  `json:"distance_m"`
	DurationS int64  `json:"duration_s"`
	// Só na visão (o motor não preenche): de onde a rota começa e o que segue congelado à frente.
	Start  string   `json:"start,omitempty"`
	Frozen []string `json:"frozen,omitempty"`
}

type Metrics struct {
	Cost         int64 `json:"cost"`
	BaselineCost int64 `json:"baseline_cost"` // referência simples (só inserção), para comparar
	ElapsedMS    int64 `json:"elapsed_ms"`
	TimeLimitHit bool  `json:"time_limit_hit"`
}

// Solution é a saída do motor.
type Solution struct {
	ContractVersion string        `json:"contract_version"`
	RunID           string        `json:"run_id"`
	Status          string        `json:"status"`
	Engine          string        `json:"engine"`
	EngineVersion   string        `json:"engine_version"`
	Routes          []Route       `json:"routes"`
	Unallocated     []Unallocated `json:"unallocated"`
	Metrics         Metrics       `json:"metrics"`
}
