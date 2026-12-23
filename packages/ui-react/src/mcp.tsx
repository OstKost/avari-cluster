import { useEffect, useId, useRef, useState, type FormEvent } from 'react';
import type { MCPTokenCreated, MCPTokenView, SessionState } from '@avari/client-sdk';
import { EmptyState, Notice, Skeleton } from './components';

export interface McpTokensClient {
  auth?: { session?: SessionState | null } | null;
  listMcpTokens(): Promise<MCPTokenView[]>;
  createMcpToken(input: { name: string; scopes: string[] }): Promise<MCPTokenCreated>;
  revokeMcpToken(id: string): Promise<void>;
}

export interface McpTokensCardProps {
  client: McpTokensClient;
  fixtureMode?: boolean;
  className?: string;
  /** Optional override; otherwise taken from the authenticated session. */
  telegramBound?: boolean;
  onChange?: (tokens: MCPTokenView[]) => void;
}

interface ScopeOption {
  scope: string;
  label: string;
  hint: string;
}

interface ScopePreset {
  id: string;
  label: string;
  testId: string;
  scopes: string[];
}

const USER_SCOPES: ScopeOption[] = [
  { scope: 'profiles:read', label: 'Чтение профилей', hint: 'Список и детали ваших ключей.' },
  { scope: 'profiles:write', label: 'Создание профилей', hint: 'Подготовка нового ключа с подтверждением в Telegram.' },
  { scope: 'profiles:export', label: 'Экспорт конфигурации', hint: 'Файл и QR только после подтверждения в Telegram.' },
];

const ADMIN_SCOPES: ScopeOption[] = [
  { scope: 'servers:read', label: 'Чтение серверов', hint: 'Статус узлов, мониторинга и trust.' },
  { scope: 'requests:read', label: 'Чтение заявок', hint: 'Регистрация и сброс пароля без секретов.' },
  { scope: 'requests:decide', label: 'Решения по заявкам', hint: 'Подготовка approve/reject с подтверждением в Telegram.' },
  { scope: 'operations:read', label: 'Чтение операций', hint: 'Статус и безопасное summary операций.' },
];

const ALL_SCOPE_LABELS: Record<string, string> = Object.fromEntries(
  [...USER_SCOPES, ...ADMIN_SCOPES].map((option) => [option.scope, option.label]),
);

const USER_PRESETS: ScopePreset[] = [
  { id: 'keys', label: 'Управление ключами', testId: 'mcp-preset-keys', scopes: USER_SCOPES.map((item) => item.scope) },
];

const ADMIN_PRESETS: ScopePreset[] = [
  { id: 'servers', label: 'Проверка серверов', testId: 'mcp-preset-servers', scopes: ['servers:read', 'operations:read'] },
  { id: 'requests', label: 'Заявки', testId: 'mcp-preset-requests', scopes: ['requests:read', 'requests:decide'] },
];

function defaultScopes(role: 'admin' | 'user'): string[] {
  return role === 'admin' ? ['servers:read', 'operations:read'] : USER_SCOPES.map((item) => item.scope);
}

function errorText(error: unknown): string {
  return error instanceof Error && error.message ? error.message : 'Не удалось выполнить действие';
}

function errorCode(error: unknown): string | undefined {
  if (error && typeof error === 'object' && 'code' in error) {
    const code = (error as { code?: unknown }).code;
    if (typeof code === 'string') return code;
  }
  return undefined;
}

function formatDateSafe(value?: string): string {
  if (!value) return '—';
  const time = Date.parse(value);
  if (Number.isNaN(time)) return value;
  try {
    return new Date(time).toLocaleString('ru-RU');
  } catch {
    return value;
  }
}

type TokenStatus = 'active' | 'revoked' | 'expired';

function tokenStatus(token: MCPTokenView): TokenStatus {
  if (token.revoked_at) return 'revoked';
  if (!token.active) return 'expired';
  const expires = Date.parse(token.expires_at);
  if (!Number.isNaN(expires) && expires <= Date.now()) return 'expired';
  return 'active';
}

const STATUS_META: Record<TokenStatus, { label: string; badge: string }> = {
  active: { label: 'Активен', badge: 'av-badge--success' },
  revoked: { label: 'Отозван', badge: 'av-badge--neutral' },
  expired: { label: 'Истёк', badge: 'av-badge--warning' },
};

function copyFallback(text: string): boolean {
  try {
    if (typeof document === 'undefined' || typeof document.execCommand !== 'function') return false;
    const area = document.createElement('textarea');
    area.value = text;
    area.setAttribute('readonly', '');
    area.style.position = 'fixed';
    area.style.opacity = '0';
    document.body.appendChild(area);
    area.select();
    const ok = document.execCommand('copy');
    document.body.removeChild(area);
    return ok;
  } catch {
    return false;
  }
}

/**
 * Shared MCP token management card for Web ЛК, Web Admin and TMA. The raw
 * token returned by create is kept only in component state for one-time
 * display; it is never written to storage, session state or logs.
 */
export function McpTokensCard({
  client,
  fixtureMode = false,
  className,
  telegramBound,
  onChange,
}: McpTokensCardProps) {
  const baseId = useId();
  const headingId = `${baseId}-title`;
  const nameId = `${baseId}-name`;
  const valueId = `${baseId}-value`;
  const session = client.auth?.session ?? null;
  const role: 'admin' | 'user' = session?.role === 'admin' ? 'admin' : 'user';
  const sessionBound = session?.telegram_bound === true;
  const scopeOptions = role === 'admin' ? ADMIN_SCOPES : USER_SCOPES;
  const presets = role === 'admin' ? ADMIN_PRESETS : USER_PRESETS;

  const [serverTelegramRequired, setServerTelegramRequired] = useState(false);
  const bound = (telegramBound ?? sessionBound) && !serverTelegramRequired;

  const [tokenName, setTokenName] = useState('');
  const [selectedScopes, setSelectedScopes] = useState<string[]>(() => defaultScopes(role));
  const [busy, setBusy] = useState(false);
  const [formError, setFormError] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [created, setCreated] = useState<MCPTokenCreated | null>(null);
  const [copied, setCopied] = useState(false);
  const [copyError, setCopyError] = useState<string | null>(null);

  const [tokens, setTokens] = useState<MCPTokenView[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [reloadKey, setReloadKey] = useState(0);
  const [revokingId, setRevokingId] = useState<string | null>(null);

  const onChangeRef = useRef(onChange);
  onChangeRef.current = onChange;

  useEffect(() => {
    setSelectedScopes(defaultScopes(role));
    setTokenName('');
    setCreated(null);
    setCopied(false);
    setCopyError(null);
    setFormError(null);
    setActionError(null);
    setServerTelegramRequired(false);
  }, [role]);

  useEffect(() => {
    let active = true;
    setLoading(true);
    setLoadError(null);
    client.listMcpTokens().then(
      (list) => {
        if (!active) return;
        setTokens(list);
        setLoading(false);
        onChangeRef.current?.(list);
      },
      (error) => {
        if (!active) return;
        setLoadError(errorText(error));
        setLoading(false);
      },
    );
    return () => {
      active = false;
    };
  }, [client, reloadKey]);

  const toggleScope = (scope: string, checked: boolean) => {
    setFormError(null);
    setSelectedScopes((previous) => {
      const next = checked ? [...previous, scope] : previous.filter((item) => item !== scope);
      return Array.from(new Set(next));
    });
  };

  const applyPreset = (preset: ScopePreset) => {
    setFormError(null);
    setSelectedScopes([...preset.scopes]);
  };

  const handleCreate = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!bound || busy) return;
    setActionError(null);
    setFormError(null);
    setCopied(false);
    setCopyError(null);
    const name = tokenName.trim();
    if (!name) {
      setFormError('Укажите название токена');
      return;
    }
    if ([...name].length > 64) {
      setFormError('Название токена должно быть не длиннее 64 символов');
      return;
    }
    if (selectedScopes.length === 0) {
      setFormError('Выберите хотя бы одно право токена');
      return;
    }
    setBusy(true);
    try {
      const result = await client.createMcpToken({ name, scopes: [...selectedScopes].sort() });
      setCreated(result);
      setTokenName('');
      setReloadKey((value) => value + 1);
    } catch (error) {
      if (errorCode(error) === 'telegram_required') setServerTelegramRequired(true);
      setActionError(errorText(error));
    } finally {
      setBusy(false);
    }
  };

  const handleRevoke = async (id: string) => {
    if (revokingId) return;
    setActionError(null);
    setCopied(false);
    setCopyError(null);
    setRevokingId(id);
    try {
      await client.revokeMcpToken(id);
      if (created?.id === id) setCreated(null);
      setReloadKey((value) => value + 1);
    } catch (error) {
      setActionError(errorText(error));
    } finally {
      setRevokingId(null);
    }
  };

  const handleCopy = async () => {
    if (!created) return;
    setCopyError(null);
    try {
      if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(created.token);
        setCopied(true);
        return;
      }
      if (copyFallback(created.token)) {
        setCopied(true);
        return;
      }
      setCopyError('Буфер обмена недоступен. Выделите токен и скопируйте его вручную.');
    } catch {
      setCopyError('Не удалось скопировать токен. Выделите его и скопируйте вручную.');
    }
  };

  const origin = typeof window !== 'undefined' && window.location?.origin ? window.location.origin : '<origin>';
  const selectedSorted = [...selectedScopes].sort();
  const securityNote = (
    <Notice variant="info" title="Безопасность MCP" testId="mcp-security-note">
      Экспорт конфигурации и QR через MCP доставляется Telegram-ботом только после подтверждения; в текстовых результатах MCP нет секретов конфигурации. Если вы используете внешнего LLM-провайдера, учитывайте, какие данные отправляются модели. Файлы и QR надёжнее получать через Telegram, Web ЛК или TMA.
    </Notice>
  );

  return (
    <section
      className={`av-card mcp-card${className ? ` ${className}` : ''}`}
      aria-labelledby={headingId}
      data-testid="mcp-tokens-card"
      data-role={role}
    >
      <div className="mcp-card__head">
        <div>
          <p className="av-eyebrow">MCP-доступ для агентов</p>
          <h2 className="av-card__title" id={headingId}>MCP-токены</h2>
          <p className="av-card__sub">
            {role === 'admin'
              ? 'Токены администратора для чтения серверов, заявок и операций. Действия с изменениями подтверждаются в Telegram-боте.'
              : 'Подключите внешний MCP-клиент к своему аккаунту. Изменения и экспорт подтверждаются inline-кнопкой в Telegram-боте.'}
          </p>
        </div>
        <div className="av-row">
          <span className="av-badge av-badge--neutral">Роль: {role}</span>
          {fixtureMode ? <span className="av-badge av-badge--warning">Fixtures</span> : null}
        </div>
      </div>

      {actionError ? (
        <Notice variant="danger" role="alert" title="Не удалось выполнить действие" testId="mcp-action-error">
          {actionError}
        </Notice>
      ) : null}

      {!bound ? (
        <Notice variant="warning" role="status" title="Telegram не привязан" testId="mcp-telegram-required">
          Telegram не привязан. Привяжите Telegram в профиле, чтобы создать MCP-токен: подтверждение выполняется через Telegram-бота или Telegram Login Widget в Web ЛК. Без привязки создание MCP-токена недоступно.
        </Notice>
      ) : (
        <>
          {created ? (
            <div className="mcp-created" data-testid="mcp-token-created">
              <p className="av-sr-only" role="status" aria-live="polite">MCP-токен создан. Он показывается один раз — скопируйте его сейчас.</p>
              <div className="av-row av-between">
                <h3 className="mcp-created__title">Токен создан</h3>
                <span className="av-badge av-badge--warning">Показан один раз</span>
              </div>
              <Notice variant="warning" title="Скопируйте токен сейчас">
                Токен показывается один раз и не сохраняется в браузере. Не передавайте его третьим лицам и не публикуйте.
              </Notice>
              <div className="av-field">
                <label htmlFor={valueId}>MCP-токен</label>
                <input
                  id={valueId}
                  className="av-input av-mono mcp-token-value"
                  readOnly
                  value={created.token}
                  data-testid="mcp-token-value"
                  onFocus={(event) => event.currentTarget.select()}
                />
                <span className="av-help">Название: {created.name} · Истекает: {formatDateSafe(created.expires_at)}</span>
              </div>
              <div className="av-row">
                <button
                  type="button"
                  className="av-btn av-btn--primary av-btn--sm"
                  onClick={() => { void handleCopy(); }}
                  data-testid="mcp-token-copy"
                >
                  {copied ? 'Скопировано' : 'Скопировать токен'}
                </button>
              </div>
              {copied ? <p className="av-note" role="status">Токен скопирован в буфер обмена.</p> : null}
              {copyError ? <Notice variant="warning" role="status" title="Копирование">{copyError}</Notice> : null}
              <p className="av-help" data-testid="mcp-token-connection">
                MCP-клиент подключается к <code className="av-mono">{origin}/mcp/v1</code> с заголовком <code className="av-mono">Authorization: Bearer &lt;token&gt;</code>.
              </p>
            </div>
          ) : null}

          <form className="av-stack av-stack--sm mcp-form" onSubmit={handleCreate} noValidate>
            <div className="av-field">
              <label htmlFor={nameId}>Название токена</label>
              <input
                id={nameId}
                className="av-input"
                name="mcp-token-name"
                value={tokenName}
                maxLength={64}
                onChange={(event) => { setTokenName(event.target.value); setFormError(null); }}
                placeholder="Например, Claude Desktop"
                autoComplete="off"
                aria-invalid={formError ? 'true' : undefined}
                data-testid="mcp-token-name"
              />
              <span className="av-help">1–64 символа; название видно только в списке ваших токенов.</span>
            </div>

            <fieldset className="mcp-fieldset">
              <legend>Права токена (scopes)</legend>
              <div className="mcp-presets" role="group" aria-label="Быстрый выбор прав">
                {presets.map((preset) => {
                  const active = preset.scopes.length === selectedSorted.length && preset.scopes.every((scope) => selectedSorted.includes(scope));
                  return (
                    <button
                      key={preset.id}
                      type="button"
                      className="av-btn av-btn--secondary av-btn--sm"
                      aria-pressed={active}
                      onClick={() => applyPreset(preset)}
                      data-testid={preset.testId}
                    >
                      {preset.label}
                    </button>
                  );
                })}
              </div>
              <div className="av-choice-list">
                {scopeOptions.map((option) => (
                  <label key={option.scope} className="av-choice">
                    <input
                      type="checkbox"
                      checked={selectedScopes.includes(option.scope)}
                      onChange={(event) => toggleScope(option.scope, event.target.checked)}
                      data-testid={`mcp-scope-${option.scope.replace(/[^a-z0-9]+/gi, '-')}`}
                    />
                    <span>
                      <strong>{option.label}</strong>
                      <span>{option.hint} <code className="av-mono">{option.scope}</code></span>
                    </span>
                  </label>
                ))}
              </div>
              {selectedScopes.length === 0 ? <span className="av-error">Выберите хотя бы одно право токена.</span> : null}
            </fieldset>

            {formError ? (
              <Notice variant="danger" role="alert" title="Проверьте форму" testId="mcp-form-error">
                {formError}
              </Notice>
            ) : null}

            <div className="av-row">
              <button
                type="submit"
                className="av-btn av-btn--primary av-btn--sm"
                disabled={busy || selectedScopes.length === 0}
                data-testid="mcp-token-create"
              >
                {busy ? 'Создаём токен…' : 'Создать токен'}
              </button>
            </div>
          </form>
        </>
      )}

      {securityNote}

      <div className="av-stack av-stack--sm">
        <div className="av-row av-between">
          <h3 className="mcp-list-title">Ваши MCP-токены</h3>
          <span className="av-badge av-badge--neutral" data-testid="mcp-token-count">{tokens.length}</span>
        </div>
        {loading ? (
          <Skeleton label="Загрузка MCP-токенов" />
        ) : loadError ? (
          <Notice
            variant="danger"
            role="alert"
            title="Не удалось загрузить MCP-токены"
            testId="mcp-token-load-error"
            actions={(
              <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={() => setReloadKey((value) => value + 1)}>
                Повторить
              </button>
            )}
          >
            {loadError}
          </Notice>
        ) : tokens.length === 0 ? (
          <div data-testid="mcp-token-empty">
            <EmptyState icon="key" title="MCP-токенов пока нет" text="Создайте токен, чтобы подключить MCP-клиент." />
          </div>
        ) : (
          <ul className="mcp-token-list">
            {tokens.map((token) => {
              const status = tokenStatus(token);
              const meta = STATUS_META[status];
              return (
                <li key={token.id} className="av-card av-card--compact mcp-token-row" data-testid={`mcp-token-${token.id}`} data-status={status}>
                  <div className="mcp-token-row__head">
                    <div className="mcp-token-row__title">
                      <strong>{token.name}</strong>
                      <code className="av-mono av-muted">{token.id}</code>
                    </div>
                    <span className={`av-badge ${meta.badge}`} data-testid={`mcp-token-status-${token.id}`}>{meta.label}</span>
                  </div>
                  <div className="mcp-token-row__scopes" data-testid={`mcp-token-scopes-${token.id}`}>
                    {token.scopes.map((scope) => (
                      <span key={scope} className="mcp-scope-item">
                        <span>{ALL_SCOPE_LABELS[scope] ?? scope}</span>
                        <code className="av-mono">{scope}</code>
                      </span>
                    ))}
                  </div>
                  <div className="mcp-token-row__meta">
                    <span>Создан: {formatDateSafe(token.created_at)}</span>
                    <span>Истекает: {formatDateSafe(token.expires_at)}</span>
                    <span>Последнее использование: {token.last_used_at ? formatDateSafe(token.last_used_at) : '—'}</span>
                    {token.revoked_at ? <span>Отозван: {formatDateSafe(token.revoked_at)}</span> : null}
                  </div>
                  {status === 'active' ? (
                    <div className="av-row">
                      <button
                        type="button"
                        className="av-btn av-btn--secondary av-btn--sm"
                        onClick={() => { void handleRevoke(token.id); }}
                        disabled={revokingId === token.id}
                        data-testid={`mcp-token-revoke-${token.id}`}
                      >
                        {revokingId === token.id ? 'Отзываем…' : 'Отозвать'}
                      </button>
                    </div>
                  ) : null}
                </li>
              );
            })}
          </ul>
        )}
      </div>
    </section>
  );
}
