export type ApiErrorKind =
  | 'unauthorized'
  | 'forbidden'
  | 'stale-trust'
  | 'conflict'
  | 'owner-unavailable'
  | 'unavailable'
  | 'not-found'
  | 'invalid'
  | 'rejected'
  | 'rate-limited'
  | 'registration-pending'
  | 'registration-rejected'
  | 'network'
  | 'no-trusted-nodes'
  | 'identity-mismatch'
  | 'registry-rejected'
  | 'not-supported'
  | 'unknown';

export class AvariError extends Error {
  readonly kind: ApiErrorKind;
  readonly status?: number;
  readonly code?: string;
  readonly retryable: boolean;
  readonly retryWithSameOperation: boolean;
  readonly details?: Record<string, unknown>;

  constructor(
    kind: ApiErrorKind,
    message: string,
    options: {
      status?: number;
      code?: string;
      retryable?: boolean;
      retryWithSameOperation?: boolean;
      details?: Record<string, unknown>;
      cause?: unknown;
    } = {},
  ) {
    super(message, { cause: options.cause });
    this.name = 'AvariError';
    this.kind = kind;
    this.status = options.status;
    this.code = options.code;
    this.retryable = options.retryable ?? ['network', 'unavailable', 'rate-limited'].includes(kind);
    this.retryWithSameOperation = options.retryWithSameOperation ?? this.retryable;
    this.details = options.details;
  }

  toJSON(): Record<string, unknown> {
    return {
      kind: this.kind,
      status: this.status,
      code: this.code,
      message: this.message,
      retryable: this.retryable,
      retryWithSameOperation: this.retryWithSameOperation,
    };
  }
}

export interface ErrorMatrixCase {
  id: string;
  status: number;
  body: { error: unknown };
}

/** Matrix recorded in _docs/development/poc-010/fixtures/errors.json. */
export const ERROR_MATRIX: readonly ErrorMatrixCase[] = [
  { id: 'http-401', status: 401, body: { error: 'reauthentication required' } },
  { id: 'http-403', status: 403, body: { error: 'forbidden' } },
  { id: 'stale-trust', status: 403, body: { error: 'fresh trust required' } },
  { id: 'owner-unavailable', status: 503, body: { error: 'owner temporarily unavailable' } },
  { id: 'no-trusted-nodes', status: 503, body: { error: 'no trusted api node available' } },
];

export function errorMessage(body: unknown): string {
  if (body && typeof body === 'object') {
    const record = body as Record<string, unknown>;
    if (typeof record.error === 'string') return record.error;
    if (record.error && typeof record.error === 'object') {
      const nested = record.error as Record<string, unknown>;
      if (typeof nested.message === 'string') return nested.message;
      if (typeof nested.code === 'string') return nested.code;
    }
    if (typeof record.message === 'string') return record.message;
  }
  return '';
}

export function classifyHttpError(status: number, body: unknown, context: { path?: string } = {}): AvariError {
  const text = errorMessage(body).toLowerCase();
  const nestedError =
    body && typeof body === 'object' && (body as Record<string, unknown>).error &&
    typeof (body as Record<string, { code?: string }>).error === 'object'
      ? (body as { error: { code?: string; message?: string; action?: string } }).error
      : undefined;
  const code = nestedError?.code;
  const action = typeof nestedError?.action === 'string' && nestedError.action ? nestedError.action : undefined;
  if (status === 400) {
    if (code === 'weak_password') {
      return new AvariError('invalid', 'Пароль должен быть 6–256 символов и содержать минимум одну букву и одну цифру', {
        status, code, retryable: false, retryWithSameOperation: false,
      });
    }
    if (code === 'invalid_role') {
      return new AvariError('invalid', 'Роль недоступна в первом релизе', { status, code, retryable: false, retryWithSameOperation: false });
    }
  }
  if (status === 401) {
    if (code === 'invalid_telegram_data') {
      return new AvariError('unauthorized', 'Данные Telegram-входа истекли. Войдите через Telegram ещё раз', {
        status, code, retryable: false, retryWithSameOperation: false,
      });
    }
    return new AvariError('unauthorized', 'Требуется вход или сессия недействительна', {
      status,
      code: code ?? 'unauthorized',
      retryable: false,
      retryWithSameOperation: false,
    });
  }
  if (status === 403) {
    if (code === 'registration_pending') {
      return new AvariError('registration-pending', 'Регистрация ожидает одобрения администратора. Вход станет доступен после подтверждения заявки', {
        status, code, retryable: false, retryWithSameOperation: false,
      });
    }
    if (code === 'registration_rejected') {
      return new AvariError('registration-rejected', 'Регистрация отклонена администратором. Вход недоступен; уточните причину у администратора', {
        status, code, retryable: false, retryWithSameOperation: false,
      });
    }
    if (code === 'self_role_change_forbidden') {
      return new AvariError('forbidden', 'Нельзя изменить собственную роль', { status, code, retryable: false, retryWithSameOperation: false });
    }
    if (code === 'invalid_telegram_data') {
      return new AvariError('forbidden', 'Не удалось проверить данные Telegram-входа. Попробуйте ещё раз', { status, code, retryable: false, retryWithSameOperation: false });
    }
    if (code === 'telegram_login_unavailable') {
      return new AvariError('forbidden', 'Вход через Telegram не настроен на сервере', { status, code, retryable: false, retryWithSameOperation: false });
    }
    if (code === 'account_not_bound') {
      return new AvariError('forbidden', 'Telegram-аккаунт не привязан к учётной записи', { status, code, retryable: false, retryWithSameOperation: false });
    }
    if (code === 'account_not_active') {
      return new AvariError('forbidden', 'Учётная запись не активна', { status, code, retryable: false, retryWithSameOperation: false });
    }
    if (code === 'telegram_required') {
      return new AvariError('forbidden', 'Привяжите Telegram-аккаунт, чтобы создавать MCP-токены', {
        status,
        code,
        retryable: false,
        retryWithSameOperation: false,
      });
    }
    if (code === 'stale_trust' || text.includes('trust') || text.includes('fresh') || code === 'fresh_trust_required') {
      return new AvariError('stale-trust', 'Требуется свежий trust checkpoint (свежее доверие)', {
        status,
        code: code ?? 'stale_trust',
        retryable: false,
        retryWithSameOperation: false,
      });
    }
    if (code === 'permission_denied' || text.includes('permission denied') || text.includes('grant required')) {
      return new AvariError('forbidden', action ? `Недостаточно прав для действия ${action}` : 'Недостаточно прав', {
        status,
        code: code ?? 'permission_denied',
        details: action ? { action } : undefined,
        retryable: false,
        retryWithSameOperation: false,
      });
    }
    return new AvariError('forbidden', 'Доступ запрещён проверкой безопасности запроса', {
      status,
      code: code ?? 'forbidden',
      retryable: false,
      retryWithSameOperation: false,
    });
  }
  if (status === 409) {
    if (code === 'telegram_already_linked') {
      return new AvariError('conflict', 'Этот Telegram-аккаунт уже привязан к другой учётной записи', { status, code, retryable: false, retryWithSameOperation: false });
    }
    if (code === 'telegram_already_bound') {
      return new AvariError('conflict', 'К учётной записи уже привязан другой Telegram-аккаунт', { status, code, retryable: false, retryWithSameOperation: false });
    }
    if (code === 'last_admin') {
      return new AvariError('conflict', 'Нельзя снять роль admin у последнего активного администратора', { status, code, retryable: false, retryWithSameOperation: false });
    }
    if (code === 'account_not_active') {
      return new AvariError('conflict', 'Аккаунт не активен; смена роли недоступна', { status, code, retryable: false, retryWithSameOperation: false });
    }
    if (code === 'conflict') {
      return new AvariError('conflict', 'Конфликт: данные уже изменились или решение уже принято. Обновите данные и повторите', { status, code, retryable: false, retryWithSameOperation: false });
    }
    return new AvariError('conflict', 'Конфликт версии или идентификатора операции', {
      status,
      code: code ?? 'conflict',
      retryable: false,
      retryWithSameOperation: false,
    });
  }
  if (status === 422) {
    return new AvariError('rejected', 'Операция отклонена узлом-владельцем', {
      status,
      code: code ?? 'rejected',
      retryable: false,
      retryWithSameOperation: false,
    });
  }
  if (status === 404) {
    if (code === 'telegram_login_invalid') {
      return new AvariError('not-found', 'Ссылка входа через Telegram недействительна или уже использована. Начните вход заново', {
        status, code, retryable: false, retryWithSameOperation: false,
      });
    }
    return new AvariError('not-found', 'Ресурс не найден', {
      status,
      code: code ?? 'not_found',
      retryable: false,
    });
  }
  if (status === 410 && code === 'telegram_login_expired') {
    return new AvariError('unauthorized', 'Время входа через Telegram истекло. Начните вход заново', {
      status, code, retryable: false, retryWithSameOperation: false,
    });
  }
  if (status === 429) {
    return new AvariError('rate-limited', 'Слишком много попыток, повторите позже', {
      status,
      code: code ?? 'rate_limited',
      retryable: true,
    });
  }
  if (status === 503) {
    if (code === 'registration_unavailable') {
      return new AvariError('unavailable', 'Обработка регистрации временно недоступна', {
        status, code, retryable: true,
      });
    }
    if (text.includes('owner') || context.path?.includes('/config') || code === 'owner_unavailable') {
      return new AvariError('owner-unavailable', 'Узел-владелец временно недоступен', {
        status,
        code: code ?? 'owner_unavailable',
        retryable: true,
      });
    }
    if (text.includes('no trusted') || code === 'no_trusted_nodes') {
      return new AvariError('no-trusted-nodes', 'Нет доступного доверенного API Node', {
        status,
        code: code ?? 'no_trusted_nodes',
        retryable: true,
      });
    }
    return new AvariError('unavailable', 'Сервис временно недоступен', {
      status,
      code: code ?? 'unavailable',
      retryable: true,
    });
  }
  if (status >= 400 && status < 500) {
    return new AvariError('invalid', 'Некорректный запрос', { status, code: code ?? 'invalid', retryable: false });
  }
  return new AvariError('unavailable', 'Сервис временно недоступен', {
    status,
    code: code ?? 'unavailable',
    retryable: true,
  });
}

export function networkError(cause?: unknown): AvariError {
  return new AvariError('network', 'Нет связи с API Node', { retryable: true, retryWithSameOperation: true, cause });
}

export function isAvariError(value: unknown): value is AvariError {
  return value instanceof AvariError;
}
