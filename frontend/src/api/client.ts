import axios from 'axios';

export const csrfKey = 'auction.csrf';
export const sessionChanged = 'auction-session-changed';

export function storeCsrf(value: string) {
  localStorage.setItem(csrfKey, value);
}

export function forgetCsrf() {
  localStorage.removeItem(csrfKey);
}

export function readCsrf() {
  return localStorage.getItem(csrfKey);
}

export const http = axios.create({
  timeout: 15_000,
  headers: { Accept: 'application/json' },
});

http.interceptors.request.use((config) => {
  const token = readCsrf();
  if (token && !['get', 'head', 'options'].includes(config.method ?? 'get')) {
    config.headers.set('X-CSRF-Token', token);
  }
  return config;
});

http.interceptors.response.use(undefined, (error: unknown) => {
  if (
    axios.isAxiosError(error) && error.response?.status === 401 &&
    ['session expired', 'authentication required', 'invalid account'].includes(error.response.data?.error?.message) &&
    error.config?.url !== '/api/users/me'
  ) {
    window.dispatchEvent(new Event(sessionChanged));
  }
  return Promise.reject(error);
});

export function httpStatus(error: unknown) {
  return axios.isAxiosError(error) ? error.response?.status : undefined;
}

export function needsNewCsrf(error: unknown) {
  return axios.isAxiosError(error) && error.response?.status === 403 &&
    error.response.data?.error?.message === 'invalid CSRF token';
}

const messages: Record<string, string> = {
  'invalid credentials': 'Проверьте логин и пароль.',
  'current password required': 'Текущий пароль указан неверно.',
  'invalid CSRF token': 'Для этого действия войдите в аккаунт заново.',
  'paid deposit and participation required': 'Для ставки необходимо зарегистрироваться и внести залог.',
  'registration is closed': 'Регистрация на эти торги закрыта.',
  'auction is not active': 'Ставки принимаются только во время торгов.',
  'bid is below minimum or exceeds maximum': 'Сумма вне доступного диапазона. Проверьте минимальную ставку.',
  'resource already exists': 'Такая запись уже существует.',
  'lot can only be edited before auction start': 'Лот можно изменить только до начала торгов.',
  'deal payment is not available': 'Срок оплаты истёк или сделка уже оплачена.',
  'only JPEG, PNG, WebP images are supported': 'Выберите изображение JPEG, PNG или WebP.',
  'multipart upload must be <=8 MiB': 'Размер запроса с фотографией превышает 8 МиБ.',
};

export function describeError(error: unknown): string {
  if (!axios.isAxiosError(error)) return 'Не удалось выполнить операцию. Попробуйте ещё раз.';
  const message = error.response?.data?.error?.message;
  if (typeof message === 'string' && messages[message]) return messages[message];
  switch (error.response?.status) {
    case 400: case 422: return 'Сервер отклонил введённые данные. Проверьте поля и состояние записи.';
    case 401: return 'Войдите в аккаунт, чтобы продолжить.';
    case 403: return 'У аккаунта нет доступа к этому действию.';
    case 404: return 'Запись недоступна или её больше нет.';
    case 409: return 'Состояние записи изменилось или действие уже выполнено. Обновите данные.';
    case 413: return 'Файл превышает допустимый размер.';
    case 429: return 'Слишком много запросов. Повторите попытку через минуту.';
    default: return 'Сервис временно недоступен. Попробуйте ещё раз.';
  }
}
