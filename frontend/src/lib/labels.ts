export const orderStatus: Record<string, string> = {
  received: 'Recebido',
  preparing: 'Em preparo',
  ready: 'Pronto',
  out_for_delivery: 'Saiu para entrega',
  delivered: 'Entregue',
  delivery_failed: 'Entrega não realizada',
  cancelled: 'Cancelado',
}

export const deliveryStatus: Record<string, string> = {
  pending: 'Sem entregador',
  assigned: 'Atribuída',
  picked_up: 'Coletada',
  in_transit: 'Em rota',
  delivered: 'Entregue',
  failed: 'Não entregue',
  cancelled: 'Cancelada',
}

export const courierStatus: Record<string, string> = {
  available: 'Disponível',
  offline: 'Offline',
  inactive: 'Inativo',
}

export const paymentMethod: Record<string, string> = {
  cash: 'Dinheiro',
  card_on_delivery: 'Cartão na entrega',
  pix: 'Pix',
  prepaid: 'Pago antecipado',
}

export const roleLabel: Record<string, string> = {
  owner: 'Proprietário',
  manager: 'Gerente',
  dispatcher: 'Despachante',
  attendant: 'Atendente',
  courier: 'Entregador',
  auditor: 'Auditor',
}

export function label(map: Record<string, string>, key: string): string {
  return map[key] ?? key
}
