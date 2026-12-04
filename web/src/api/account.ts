import { clearSession, platformRequest } from './platform';

export type Account = {
  id: string;
  email: string;
  display_name: string;
  organization_id: string;
  role: 'owner' | 'admin' | 'member';
};

export type LoginSession = {
  id: string;
  current: boolean;
  created_at: string;
  last_seen_at: string;
  expires_at: string;
};

export const roleNames: Record<Account['role'], string> = { owner: '所有者', admin: '管理员', member: '成员' };

export const accountApi = {
  current: () => platformRequest<Account>('/me'),
  login: (email: string, password: string) => platformRequest<Account>('/auth/login', { method: 'POST', body: JSON.stringify({ email, password }) }),
  logout: async () => {
    await platformRequest<void>('/auth/logout', { method: 'POST' });
    clearSession();
  },
  updateProfile: (display_name: string) => platformRequest<Account>('/me', { method: 'PATCH', body: JSON.stringify({ display_name }) }),
  updatePassword: async (current_password: string, new_password: string) => {
    await platformRequest<void>('/me/password', { method: 'POST', body: JSON.stringify({ current_password, new_password }) });
    clearSession();
  },
  sessions: (cursor = '') => platformRequest<{ items: LoginSession[]; next_cursor: string }>(`/me/sessions?${new URLSearchParams({ cursor })}`),
  revoke: (id: string) => platformRequest<void>(`/me/sessions/${encodeURIComponent(id)}`, { method: 'DELETE' }),
};
