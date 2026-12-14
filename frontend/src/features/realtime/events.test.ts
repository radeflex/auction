import { describe, expect, it } from 'vitest';
import { parseSocketEvent, socketUrl } from './events';

describe('WebSocket Go Backend', () => {
  it('читает разные серверные конверты', () => {
    const connected = { type: 'CONNECTED', channel: 'auction:9', server_time: '2026-12-10T12:15:00Z' };
    const bid = { event_id: 1, kind: 'BID_PLACED', payload: { auction_id: 9, lot_id: 2 } };
    const notice = { type: 'NOTIFICATION_CREATED', event_id: 1, notification_id: 7, title: 'BID_PLACED' };
    for (const message of [connected, bid, notice]) {
      expect(parseSocketEvent(JSON.stringify(message))).toEqual(message);
    }
  });

  it.each(['{', 'null', '{"type":"BID_PLACED"}', '{"event_id":1,"kind":"AUCTION_FINISHED","payload":{}}'])(
    'игнорирует некорректный кадр %s', (frame) => expect(parseSocketEvent(frame)).toBeNull(),
  );

  it('строит адрес WS/WSS на текущем origin', () => {
    expect(socketUrl('/ws/auctions/9', 'https://auction.example')).toBe('wss://auction.example/ws/auctions/9');
    expect(socketUrl('/ws/notifications', 'http://localhost:5173')).toBe('ws://localhost:5173/ws/notifications');
  });
});
