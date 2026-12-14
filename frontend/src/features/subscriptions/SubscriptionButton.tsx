import { Bell, BellOff } from 'lucide-react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../../api/services';
import { keys } from '../../api/queries';
import { Feedback, QueryFailure } from '../../components/ui';
import { useSession } from '../session/useSession';

export function SubscriptionButton({ type, id }: { type: 'topic' | 'lot'; id: number }) {
  const { data: user } = useSession();
  const client = useQueryClient();
  const subscriptions = useQuery({
    queryKey: [...keys.subscriptions, user?.id],
    queryFn: ({ signal }) => api.subscriptions(signal),
    enabled: Boolean(user),
  });
  const items = type === 'topic' ? subscriptions.data?.topics : subscriptions.data?.lots;
  const subscribed = items?.some((item) => item.id === id) ?? false;
  const change = useMutation({
    mutationFn: () => type === 'topic' ? api.subscribeTopic(id, subscribed) : api.subscribeLot(id),
    onSuccess: () => client.invalidateQueries({ queryKey: keys.subscriptions }),
  });
  if (!user) return null;
  if (subscriptions.isError) return <QueryFailure error={subscriptions.error} retry={subscriptions.refetch} />;
  return <div className="subscription-control">
    <button className="button button-outline" disabled={subscriptions.isPending || change.isPending || (type === 'lot' && subscribed)}
      onClick={() => change.mutate()}>
      {subscribed && type === 'topic' ? <BellOff size={17} /> : <Bell size={17} />}
      {subscriptions.isPending ? 'Проверяем подписку…' : change.isPending ? 'Сохраняем…' :
        subscribed ? (type === 'topic' ? 'Отписаться от тематики' : 'Вы подписаны') :
          type === 'topic' ? 'Следить за тематикой' : 'Следить за лотом'}
    </button>
    <Feedback error={change.error} />
  </div>;
}
