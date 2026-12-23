import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { MCPTokenView, SessionState } from '@avari/client-sdk';
import { McpTokensCard } from '../src';

function session(role: 'user' | 'admin', telegramBound: boolean): SessionState {
  return {
    actorId: role === 'admin' ? 'admin-main' : 'user-alexey',
    role,
    csrfToken: 'x'.repeat(32),
    nodeId: 'node-a',
    cluster: 'cluster-synthetic',
    permissions: [],
    grants: [],
    authenticated: true,
    telegram_bound: telegramBound,
  };
}

function makeMockClient(options: { role?: 'user' | 'admin'; bound?: boolean; initial?: MCPTokenView[] } = {}) {
  const { role = 'user', bound = true } = options;
  const tokens: MCPTokenView[] = (options.initial ?? []).map((token) => ({ ...token, scopes: [...token.scopes] }));
  const listMcpTokens = vi.fn(async () => tokens.map((token) => ({ ...token, scopes: [...token.scopes] })));
  const createMcpToken = vi.fn(async ({ name, scopes }: { name: string; scopes: string[] }) => {
    const id = `mcp-${tokens.length + 1}`;
    const createdAt = new Date().toISOString();
    const expiresAt = new Date(Date.now() + 86400000).toISOString();
    tokens.unshift({ id, name, scopes: [...scopes].sort(), created_at: createdAt, expires_at: expiresAt, active: true });
    return { id, token: `fx-mcp-${id}-secret`, name, scopes: [...scopes].sort(), expires_at: expiresAt };
  });
  const revokeMcpToken = vi.fn(async (id: string) => {
    const record = tokens.find((token) => token.id === id);
    if (record) {
      record.revoked_at = new Date().toISOString();
      record.active = false;
    }
  });
  const client = {
    auth: { session: session(role, bound) },
    listMcpTokens,
    createMcpToken,
    revokeMcpToken,
  };
  return { client, tokens, listMcpTokens, createMcpToken, revokeMcpToken };
}

function storageSnapshot(): string {
  const scope = globalThis as typeof globalThis & { window?: { localStorage?: Storage; sessionStorage?: Storage }; localStorage?: Storage; sessionStorage?: Storage };
  const stores = [scope.localStorage, scope.sessionStorage, scope.window?.localStorage, scope.window?.sessionStorage].filter(
    (store): store is Storage => !!store && typeof store.getItem === 'function',
  );
  return stores.map((store) => {
    try {
      return JSON.stringify(store);
    } catch {
      return '';
    }
  }).join('|');
}

afterEach(() => {
  vi.restoreAllMocks();
});

describe('McpTokensCard', () => {
  it('shows only the Telegram-required notice and no create form for an unbound account', async () => {
    const { client } = makeMockClient({ bound: false });
    render(<McpTokensCard client={client} />);
    const notice = await screen.findByTestId('mcp-telegram-required');
    expect(notice).toHaveTextContent(/Telegram не привязан/);
    expect(notice).toHaveTextContent(/Web ЛК|Telegram/i);
    expect(screen.queryByTestId('mcp-token-create')).not.toBeInTheDocument();
    expect(screen.queryByTestId('mcp-token-name')).not.toBeInTheDocument();
    expect(screen.getByTestId('mcp-security-note')).toHaveTextContent(/Telegram-ботом/);
    expect(await screen.findByTestId('mcp-token-empty')).toHaveTextContent(/MCP-токенов пока нет/);
    expect(screen.getByRole('heading', { name: 'MCP-токены' })).toBeInTheDocument();
  });

  it('creates a token with selected user scopes, shows it once, copies it and never stores it', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
    const storageProto = typeof Storage !== 'undefined' ? Storage.prototype : null;
    const setItemSpy = storageProto ? vi.spyOn(storageProto, 'setItem') : null;
    const { client, createMcpToken, revokeMcpToken } = makeMockClient();
    const onChange = vi.fn();
    render(<McpTokensCard client={client} onChange={onChange} />);
    await screen.findByTestId('mcp-token-empty');

    // Default user preset selects all three scopes; allow a subset.
    for (const scope of ['profiles-read', 'profiles-write', 'profiles-export']) {
      expect(screen.getByTestId(`mcp-scope-${scope}`)).toBeChecked();
    }
    fireEvent.click(screen.getByTestId('mcp-scope-profiles-write'));
    expect(screen.getByTestId('mcp-scope-profiles-write')).not.toBeChecked();
    fireEvent.click(screen.getByTestId('mcp-preset-keys'));
    expect(screen.getByTestId('mcp-scope-profiles-write')).toBeChecked();
    fireEvent.click(screen.getByTestId('mcp-scope-profiles-write'));

    const nameInput = screen.getByLabelText('Название токена');
    fireEvent.change(nameInput, { target: { value: '  Claude Desktop  ' } });
    fireEvent.click(screen.getByTestId('mcp-token-create'));

    const createdPanel = await screen.findByTestId('mcp-token-created');
    expect(createMcpToken).toHaveBeenCalledWith({ name: 'Claude Desktop', scopes: ['profiles:export', 'profiles:read'] });
    const tokenValue = within(createdPanel).getByTestId('mcp-token-value') as HTMLInputElement;
    expect(tokenValue.value).toBe('fx-mcp-mcp-1-secret');
    expect(tokenValue.readOnly).toBe(true);
    expect(createdPanel).toHaveTextContent(/показывается один раз/i);
    expect(createdPanel).toHaveTextContent(/не сохраняется в браузере/i);
    expect(within(createdPanel).getByTestId('mcp-token-connection')).toHaveTextContent('/mcp/v1');
    expect(within(createdPanel).getByTestId('mcp-token-connection')).toHaveTextContent('Authorization: Bearer');

    // Raw token is absent from storage and from the token list metadata.
    const token = tokenValue.value;
    expect(storageSnapshot()).not.toContain(token);
    expect(setItemSpy?.mock.calls.some((call) => String(call[1]).includes(token)) ?? false).toBe(false);
    expect(document.body.textContent ?? '').not.toContain(token);
    const row = await screen.findByTestId('mcp-token-mcp-1');
    expect(row).toHaveTextContent('Claude Desktop');
    expect(row).toHaveTextContent('Активен');
    expect(row).not.toHaveTextContent(token);
    expect(screen.getByTestId('mcp-token-scopes-mcp-1')).toHaveTextContent('profiles:read');
    expect(screen.getByTestId('mcp-token-scopes-mcp-1')).toHaveTextContent('profiles:export');

    fireEvent.click(screen.getByTestId('mcp-token-copy'));
    await waitFor(() => expect(writeText).toHaveBeenCalledWith(token));
    expect(await screen.findByText('Токен скопирован в буфер обмена.')).toBeInTheDocument();
    expect(screen.getByTestId('mcp-token-copy')).toHaveTextContent('Скопировано');

    // Revoke: API called, list reloaded with revoked status, one-time panel cleared.
    fireEvent.click(screen.getByTestId('mcp-token-revoke-mcp-1'));
    await waitFor(() => expect(revokeMcpToken).toHaveBeenCalledWith('mcp-1'));
    await waitFor(() => expect(screen.getByTestId('mcp-token-mcp-1')).toHaveAttribute('data-status', 'revoked'));
    expect(screen.getByTestId('mcp-token-mcp-1')).toHaveTextContent('Отозван');
    expect(screen.queryByTestId('mcp-token-revoke-mcp-1')).not.toBeInTheDocument();
    expect(screen.queryByTestId('mcp-token-created')).not.toBeInTheDocument();
    expect(onChange).toHaveBeenCalled();
  });

  it('supports admin presets and rejects user-only scopes', async () => {
    const { client, createMcpToken } = makeMockClient({ role: 'admin' });
    render(<McpTokensCard client={client} />);
    await screen.findByTestId('mcp-token-empty');
    expect(screen.queryByTestId('mcp-scope-profiles-read')).not.toBeInTheDocument();
    expect(screen.getByTestId('mcp-preset-servers')).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByTestId('mcp-preset-requests')).toHaveTextContent('Заявки');
    expect(screen.getByTestId('mcp-scope-servers-read')).toBeChecked();
    expect(screen.getByTestId('mcp-scope-operations-read')).toBeChecked();
    expect(screen.getByTestId('mcp-scope-requests-read')).not.toBeChecked();

    fireEvent.click(screen.getByTestId('mcp-preset-requests'));
    expect(screen.getByTestId('mcp-scope-requests-read')).toBeChecked();
    expect(screen.getByTestId('mcp-scope-requests-decide')).toBeChecked();
    expect(screen.getByTestId('mcp-scope-servers-read')).not.toBeChecked();
    expect(screen.getByTestId('mcp-preset-requests')).toHaveAttribute('aria-pressed', 'true');

    fireEvent.click(screen.getByTestId('mcp-preset-servers'));
    fireEvent.change(screen.getByLabelText('Название токена'), { target: { value: 'Admin servers' } });
    fireEvent.click(screen.getByTestId('mcp-token-create'));
    await waitFor(() => expect(createMcpToken).toHaveBeenCalledWith({ name: 'Admin servers', scopes: ['operations:read', 'servers:read'] }));
    expect(await screen.findByTestId('mcp-token-created')).toBeInTheDocument();
    expect(await screen.findByTestId('mcp-token-mcp-1')).toHaveTextContent('operations:read');
  });

  it('renders loading, empty, revoked and expired states safely', async () => {
    const expired: MCPTokenView = {
      id: 'mcp-expired', name: 'Old', scopes: ['profiles:read'],
      created_at: 'not-a-date', expires_at: 'not-a-date', active: false,
    };
    const revoked: MCPTokenView = {
      id: 'mcp-revoked', name: 'Revoked', scopes: ['profiles:read'],
      created_at: '2026-01-01T00:00:00Z', expires_at: '2026-04-01T00:00:00Z', revoked_at: '2026-02-01T00:00:00Z', active: false,
    };
    let resolveList: (value: MCPTokenView[]) => void = () => undefined;
    const pending = new Promise<MCPTokenView[]>((resolve) => { resolveList = resolve; });
    const client = {
      auth: { session: session('user', true) },
      listMcpTokens: vi.fn().mockReturnValueOnce(pending).mockResolvedValue([expired, revoked]),
      createMcpToken: vi.fn(),
      revokeMcpToken: vi.fn(),
    };
    render(<McpTokensCard client={client} />);
    expect(screen.getByRole('status', { name: 'Загрузка MCP-токенов' })).toBeInTheDocument();
    resolveList([expired, revoked]);
    expect(await screen.findByTestId('mcp-token-mcp-expired')).toHaveTextContent('Истёк');
    expect(screen.getByTestId('mcp-token-mcp-expired')).toHaveTextContent('not-a-date');
    expect(screen.getByTestId('mcp-token-mcp-revoked')).toHaveTextContent('Отозван');
    expect(screen.queryByTestId('mcp-token-revoke-mcp-expired')).not.toBeInTheDocument();
    expect(screen.queryByTestId('mcp-token-revoke-mcp-revoked')).not.toBeInTheDocument();

    // Retry after a load error.
    const errorClient = {
      auth: { session: session('user', true) },
      listMcpTokens: vi.fn().mockRejectedValueOnce(new Error('Сеть недоступна')).mockResolvedValueOnce([]),
      createMcpToken: vi.fn(),
      revokeMcpToken: vi.fn(),
    };
    const consoleError = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    const { unmount } = render(<McpTokensCard client={errorClient} />);
    expect(await screen.findByTestId('mcp-token-load-error')).toHaveTextContent('Сеть недоступна');
    expect(screen.getByRole('alert')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Повторить' }));
    expect(await screen.findByTestId('mcp-token-empty')).toBeInTheDocument();
    consoleError.mockRestore();
    unmount();
  });

  it('validates the form and handles create errors including telegram_required', async () => {
    const telegramError = Object.assign(new Error('Привяжите Telegram-аккаунт, чтобы создавать MCP-токены'), { code: 'telegram_required' });
    const { client, createMcpToken } = makeMockClient();
    createMcpToken.mockRejectedValueOnce(telegramError);
    const { unmount } = render(<McpTokensCard client={client} />);
    await screen.findByTestId('mcp-token-empty');
    fireEvent.click(screen.getByTestId('mcp-token-create'));
    expect(await screen.findByTestId('mcp-form-error')).toHaveTextContent('Укажите название токена');
    expect(createMcpToken).not.toHaveBeenCalled();

    // No scopes disables the create button.
    for (const scope of ['profiles-read', 'profiles-write', 'profiles-export']) {
      fireEvent.click(screen.getByTestId(`mcp-scope-${scope}`));
    }
    expect(screen.getByTestId('mcp-token-create')).toBeDisabled();
    expect(screen.getByText('Выберите хотя бы одно право токена.')).toBeInTheDocument();
    fireEvent.click(screen.getByTestId('mcp-preset-keys'));

    fireEvent.change(screen.getByLabelText('Название токена'), { target: { value: 'One' } });
    fireEvent.click(screen.getByTestId('mcp-token-create'));
    expect(await screen.findByTestId('mcp-action-error')).toHaveRole('alert');
    expect(await screen.findByTestId('mcp-telegram-required')).toHaveTextContent(/Telegram не привязан/);
    expect(screen.queryByTestId('mcp-token-create')).not.toBeInTheDocument();
    unmount();
  });

  it('keeps accessible labels for scopes and name', async () => {
    const { client } = makeMockClient();
    render(<McpTokensCard client={client} />);
    await screen.findByTestId('mcp-token-empty');
    expect(screen.getByLabelText('Название токена')).toHaveAttribute('maxlength', '64');
    expect(screen.getByRole('checkbox', { name: /Чтение профилей/ })).toBeChecked();
    expect(screen.getByRole('button', { name: 'Создать токен' })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'MCP-токены' })).toBeInTheDocument();
    expect(screen.getByRole('group', { name: 'Быстрый выбор прав' })).toBeInTheDocument();
  });
});
