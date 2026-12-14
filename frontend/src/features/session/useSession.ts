import { useQuery } from '@tanstack/react-query';
import { api } from '../../api/services';
import { keys } from '../../api/queries';
import { httpStatus } from '../../api/client';

export function useSession() {
  return useQuery({
    queryKey: keys.me,
    queryFn: ({ signal }) => api.me(signal),
    staleTime: 30_000,
    retry: (count, error) => count === 0 && (httpStatus(error) ?? 500) >= 500,
  });
}
