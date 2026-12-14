import { useMutation, useQueryClient } from '@tanstack/react-query';
import { ExternalLink } from 'lucide-react';
import { refreshPayments } from '../api/queries';
import { api } from '../api/services';
import type { Payment } from '../api/types';
import { money } from '../utils/format';
import { Feedback } from './ui';

function paymentLink(value: string) {
  try {
    const url = new URL(value);
    return ['https:', 'http:'].includes(url.protocol) ? url.href : null;
  } catch {
    return null;
  }
}

export function PaymentPanel({ payment, onConfirmed }: { payment: Payment; onConfirmed?: () => unknown }) {
  const client = useQueryClient();
  const confirm = useMutation({
    mutationFn: () => api.confirmMockPayment(payment.id),
    onSuccess: async () => {
      await refreshPayments(client);
      onConfirmed?.();
    },
  });
  const href = paymentLink(payment.payment_url);
  return <div className="payment-panel">
    <strong>{money(payment.amount)}</strong>
    {payment.status === 'PENDING' ? payment.mode === 'mock' ? <>
      <p>Тестовый платёж. Деньги не списываются.</p>
      <button className="button" disabled={confirm.isPending || confirm.isSuccess} onClick={() => confirm.mutate()}>
        {confirm.isPending ? 'Подтверждаем…' : 'Подтвердить тестовый платёж'}
      </button>
    </> : href ? <>
      <a className="button" href={href} target="_blank" rel="noopener noreferrer">Открыть страницу оплаты <ExternalLink size={16} /></a>
      <p>После оплаты вернитесь сюда и проверьте статус.</p>
    </> : <p>Платёжный сервис пока не предоставил ссылку.</p> : <p>Этот платёж уже обработан.</p>}
    <Feedback error={confirm.error} success={confirm.isSuccess ? 'Тестовый платёж подтверждён сервером.' : undefined} />
  </div>;
}
