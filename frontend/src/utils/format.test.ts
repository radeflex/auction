import { describe, expect, it } from 'vitest';
import { countdown, MAX_KOPECKS, minimumBid, routeId, toKopecks } from './format';

describe('денежные значения API', () => {
  it.each([['0,01', 1], ['19.90', 1990], ['1.01', 101], [' 12 ', 1200], ['10000000000', MAX_KOPECKS]])(
    'преобразует %s в %d копеек', (input, expected) => expect(toKopecks(input)).toBe(expected),
  );

  it.each(['0', '-1', '1e3', '1,001', '10000000000.01', '1.00.00', ''])(
    'отклоняет сумму %s', (input) => expect(toKopecks(input)).toBeNull(),
  );

  it('показывает начальную цену до первой ставки, затем учитывает шаг', () => {
    const auction = { leader_id: null, start_price: 10000, current_price: 0, min_step: 500 };
    expect(minimumBid(auction)).toBe(10000);
    expect(minimumBid({ ...auction, leader_id: 123, current_price: 12000 })).toBe(12500);
  });
});

describe('отображение торгов', () => {
  it('учитывает дни, округляет секунды вверх и не показывает отрицательное время', () => {
    expect(countdown(86_401_100)).toBe('1 д · 00:00:02');
    expect(countdown(-2_000)).toBe('00:00:00');
  });

  it('отклоняет недопустимые идентификаторы', () => {
    expect(routeId(undefined)).toBe(0);
    expect(routeId('-1')).toBe(0);
    expect(routeId('9007199254740992')).toBe(0);
    expect(routeId('12')).toBe(12);
  });
});
