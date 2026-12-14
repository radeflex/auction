import { z } from 'zod';

const event = z.union([
  z.object({ type: z.literal('CONNECTED'), channel: z.string(), server_time: z.iso.datetime({ offset: true }) }),
  z.object({
    event_id: z.number().int().positive(),
    kind: z.string(),
    payload: z.object({ auction_id: z.number().int(), lot_id: z.number().int() }),
  }),
  z.object({
    type: z.literal('NOTIFICATION_CREATED'),
    event_id: z.number().int().positive(),
    notification_id: z.number().int().positive(),
    title: z.string(),
  }),
]);

export function parseSocketEvent(frame: unknown) {
  if (typeof frame !== 'string') return null;
  try {
    const result = event.safeParse(JSON.parse(frame));
    return result.success ? result.data : null;
  } catch {
    return null;
  }
}

export function socketUrl(path: string, origin: string) {
  const address = new URL(path, origin);
  address.protocol = address.protocol === 'https:' ? 'wss:' : 'ws:';
  return address.href;
}
