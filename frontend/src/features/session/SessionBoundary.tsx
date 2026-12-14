import { useEffect } from 'react';
import { Navigate, Outlet, useLocation } from 'react-router-dom';
import { useQueryClient } from '@tanstack/react-query';
import { csrfKey, sessionChanged } from '../../api/client';
import { keys } from '../../api/queries';
import { Empty, QueryFailure } from '../../components/ui';
import { useSession } from './useSession';

export function SessionSync() {
  const client = useQueryClient();
  useEffect(() => {
    function refresh() {
      client.removeQueries({ queryKey: keys.private });
      client.removeQueries({ queryKey: ['lot'], predicate: (query) => query.queryKey[2] !== 0 });
      void client.invalidateQueries({ queryKey: keys.me });
    }
    function onStorage(event: StorageEvent) {
      if (event.key === csrfKey || event.key === null) refresh();
    }
    window.addEventListener('storage', onStorage);
    window.addEventListener(sessionChanged, refresh);
    return () => {
      window.removeEventListener('storage', onStorage);
      window.removeEventListener(sessionChanged, refresh);
    };
  }, [client]);
  return null;
}

export function RequireSession({ admin = false }: { admin?: boolean }) {
  const session = useSession();
  const location = useLocation();
  if (session.isPending) return <Empty loading title="Проверяем сессию…" />;
  if (session.isError) return <QueryFailure error={session.error} retry={session.refetch} />;
  if (!session.data) {
    return <Navigate to="/login" state={{ from: location.pathname + location.search }} replace />;
  }
  if (admin && session.data.role !== 'ADMIN') return <Empty title="Доступ ограничен" text="Этот раздел доступен администратору." />;
  return <Outlet />;
}
