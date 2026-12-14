import { z } from 'zod';
import { MAX_KOPECKS, money, toKopecks } from '../../utils/format';

export const text = (min: number, max: number) => z.string().trim().refine(
  (value) => [...value].length >= min && [...value].length <= max,
  min ? `От ${min} до ${max} символов` : `До ${max} символов`,
);
export const login = z.string().trim().regex(/^[\p{L}\p{N}]{3,30}$/u, 'От 3 до 30 букв или цифр');
export const email = z.email('Введите корректный email').max(100, 'До 100 символов');
export const password = z.string().refine((value) => {
  const bytes = new TextEncoder().encode(value).length;
  return bytes >= 10 && bytes <= 72;
}, 'Пароль должен занимать от 10 до 72 байт');
export const amount = z.string().refine(
  (value) => toKopecks(value) !== null,
  `Введите сумму от ${money(1)} до ${money(MAX_KOPECKS)} с точностью до копейки`,
);
export const identifier = z.string().regex(/^[1-9]\d*$/, 'Введите положительный ID')
  .refine((value) => Number.isSafeInteger(Number(value)), 'Слишком большой ID');
