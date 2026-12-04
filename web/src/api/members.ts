import { platformRequest } from './platform';
import type { Account } from './account';

export type Member = Pick<Account, 'id' | 'email' | 'display_name' | 'role'> & { state: 'active' | 'disabled'; updated_at: string };
export type Invitation = { id: string; email: string; state: 'pending' | 'accepted' | 'revoked' | 'expired'; expires_at: string; created_at: string };
export type AuditEvent = { id: string; actor_id: string | null; action: string; target_id: string; result: string; request_id: string; created_at: string };
export type ActionLink = { id: string; action_url: string; expires_at: string };
export type ListPage<Item> = { items: Item[]; next_cursor: string };

function list<Item>(path: string, filters: Record<string, string>) {
  return platformRequest<ListPage<Item>>(`${path}?${new URLSearchParams(Object.entries(filters).filter(([, value]) => value))}`);
}

export const membersApi = {
  members: (filters: Record<string, string>) => list<Member>('/admin/members', filters),
  member: (id: string) => platformRequest<Member>(`/admin/members/${encodeURIComponent(id)}`),
  invitations: (filters: Record<string, string>) => list<Invitation>('/admin/invitations', filters),
  audit: (filters: Record<string, string>) => list<AuditEvent>('/admin/audit', filters),
  invite: (email: string) => platformRequest<ActionLink>('/admin/invitations', { method: 'POST', body: JSON.stringify({ email }) }),
  revoke: (id: string) => platformRequest<void>(`/admin/invitations/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  reset: (id: string) => platformRequest<ActionLink>(`/admin/members/${encodeURIComponent(id)}/reset`, { method: 'POST' }),
  change: (id: string, key: 'display_name' | 'role' | 'state', value: string) => platformRequest<Member>(`/admin/members/${encodeURIComponent(id)}${key === 'display_name' ? '' : `/${key}`}`, { method: key === 'display_name' ? 'PATCH' : 'PUT', body: JSON.stringify({ [key]: value }) }),
  transfer: (member_id: string, current_password: string) => platformRequest<void>('/admin/ownership-transfer', { method: 'POST', body: JSON.stringify({ member_id, current_password }) }),
  consume: (reset: boolean, token: string, display_name: string, password: string) => platformRequest<void>(reset ? '/auth/reset-password' : '/auth/accept-invitation', { method: 'POST', body: JSON.stringify(reset ? { token, new_password: password } : { token, display_name, password }) }),
};
