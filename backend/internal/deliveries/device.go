package deliveries

import (
	"context"
	"time"
)

type deviceKey struct{}

// WithDeviceTime anexa a hora em que o aparelho do entregador registrou o passo (pode ter
// sido sem rede, bem antes do envio). Só vai para a auditoria: o servidor nunca a usa para
// decidir conflito nem para os horários da entrega (diretriz §17: não confiar no relógio do cliente).
func WithDeviceTime(ctx context.Context, t *time.Time) context.Context {
	if t == nil {
		return ctx
	}
	return context.WithValue(ctx, deviceKey{}, t.UTC())
}

// stepRecord é o que a auditoria do passo guarda: a entrega e, se veio, a hora do aparelho.
func stepRecord(ctx context.Context, d Delivery) any {
	t, ok := ctx.Value(deviceKey{}).(time.Time)
	if !ok {
		return d
	}
	return struct {
		Delivery
		DeviceAt time.Time `json:"device_at"`
	}{d, t}
}
