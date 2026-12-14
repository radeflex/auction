import { useEffect, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { keys, refreshLot, refreshPayments } from '../../api/queries';
import { parseSocketEvent, socketUrl } from './events';

export function useSocket(path: string | null, auctionId?: number, userId?: number) {
  const client = useQueryClient();
  const [connectedTo, setConnectedTo] = useState<WebSocket | null>(null);

  useEffect(() => {
    if (!path) return;
    let socket: WebSocket;
    let reconnect: number | undefined;
    let timer: number | undefined;
    let attempts = 0;
    let disposed = false;
    const seen = new Set<number>();

    function resync() {
      if (auctionId !== undefined) {
        void client.invalidateQueries({ queryKey: keys.auction(auctionId) });
      } else {
        void client.invalidateQueries({ queryKey: keys.notices });
        void refreshPayments(client);
      }
    }

    function connect() {
      socket = new WebSocket(socketUrl(path!, window.location.origin));
      socket.onmessage = ({ data }) => {
        if (disposed) return;
        const event = parseSocketEvent(data);
        if (!event) return;
        if ('type' in event && event.type === 'CONNECTED') {
          attempts = 0;
          setConnectedTo(socket);
          resync();
          return;
        }
        if (seen.has(event.event_id)) return;
        if ('kind' in event && event.payload.auction_id !== auctionId) return;
        seen.add(event.event_id);
        if (seen.size > 256) seen.delete(seen.values().next().value!);

        // A transaction can emit several outbox records. Read a single REST snapshot.
        window.clearTimeout(timer);
        timer = window.setTimeout(resync, 160);
        if ('kind' in event && event.kind === 'AUCTION_FINISHED') {
          void refreshLot(client, event.payload.lot_id);
          void refreshPayments(client);
        }
      };
      socket.onclose = () => {
        if (disposed) return;
        setConnectedTo(null);
        reconnect = window.setTimeout(connect, Math.min(20_000, 1_000 * 2 ** attempts++));
      };
    }

    connect();
    return () => {
      disposed = true;
      window.clearTimeout(reconnect);
      window.clearTimeout(timer);
      socket.close();
    };
  }, [path, auctionId, userId, client]);

  return Boolean(path && connectedTo?.url === socketUrl(path, window.location.origin) &&
    connectedTo.readyState === WebSocket.OPEN);
}
