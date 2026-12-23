import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { ClusterArchitecture, ConfigExportSheet, ConfirmDialog, EmptyState, Icon, IconSprite, LoginScreen, Notice, OperationCard, Sheet, StatusBadge, ThemeSwitch } from '../src';
import { encodeQr } from '../src/qr';

describe('shared UI components', () => {
  it('renders accessible status text and icons without relying on color', () => {
    render(<><IconSprite /><StatusBadge status="Pending" /><StatusBadge status="Conflict" /><StatusBadge status="Forbidden" /></>);
    expect(screen.getByText('Ожидает узел-владелец')).toBeInTheDocument();
    expect(screen.getByText('Конфликт версии')).toBeInTheDocument();
    expect(screen.getByText('Недостаточно прав')).toBeInTheDocument();
    expect(document.querySelector('#i-key')).toBeInTheDocument();
  });

  it('Sheet traps Escape, closes and returns focus to trigger', () => {
    function Harness() {
      const [open, setOpen] = useState(false);
      return (
        <>
          <button type="button" onClick={() => setOpen(true)}>Открыть</button>
          <Sheet open={open} onClose={() => setOpen(false)} title="Проверка">
            <button type="button">Внутри</button>
          </Sheet>
        </>
      );
    }
    render(<Harness />);
    const trigger = screen.getByRole('button', { name: 'Открыть' });
    trigger.focus();
    fireEvent.click(trigger);
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    fireEvent.keyDown(document, { key: 'Escape' });
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(trigger).toHaveFocus();
  });

  it('Sheet keeps focus while parent rerenders and prioritizes the first input', () => {
    function Harness() {
      const [open, setOpen] = useState(false);
      const [value, setValue] = useState('');
      return (
        <>
          <button type="button" onClick={() => setOpen(true)}>Открыть форму</button>
          <Sheet open={open} onClose={() => setOpen(false)} title="Создать ключ">
            <input aria-label="Название" value={value} onChange={(event) => setValue(event.target.value)} />
            <button type="button">Отмена</button>
          </Sheet>
        </>
      );
    }
    render(<Harness />);
    fireEvent.click(screen.getByRole('button', { name: 'Открыть форму' }));
    const input = screen.getByLabelText('Название');
    expect(input).toHaveFocus();
    fireEvent.change(input, { target: { value: 'a' } });
    expect(input).toHaveFocus();
    fireEvent.change(input, { target: { value: 'abcdef' } });
    expect(input).toHaveFocus();
    expect(input).toHaveValue('abcdef');
  });

  it('ConfirmDialog starts focus on the safe cancel action', () => {
    const onConfirm = vi.fn();
    const onCancel = vi.fn();
    render(
      <ConfirmDialog
        open
        title="Отозвать профиль?"
        targetLabel="Профиль"
        target="MacBook Pro"
        consequence="Профиль будет отозван после подтверждения Owner."
        confirmLabel="Отозвать"
        onConfirm={onConfirm}
        onCancel={onCancel}
      />,
    );
    expect(screen.getByTestId('cancel-action')).toHaveFocus();
    fireEvent.click(screen.getByTestId('confirm-action'));
    expect(onConfirm).toHaveBeenCalledTimes(1);
  });

  it('themes switch updates aria-pressed', () => {
    function Harness() {
      const [theme, setTheme] = useState<'dark' | 'light' | 'fantasy'>('dark');
      return <ThemeSwitch theme={theme} onChange={setTheme} />;
    }
    render(<Harness />);
    const light = screen.getByRole('button', { name: 'Light' });
    fireEvent.click(light);
    expect(light).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByRole('button', { name: 'Dark' })).toHaveAttribute('aria-pressed', 'false');
  });

  it('Notice and EmptyState expose roles and text', () => {
    render(<><Notice variant="danger" role="alert" title="Ошибка">Причина</Notice><EmptyState title="Пусто" text="Нет данных" /><Icon name="key" /></>);
    expect(screen.getByRole('alert')).toHaveTextContent('Причина');
    expect(screen.getByText('Нет данных')).toBeInTheDocument();
  });

  it('LoginScreen renders Telegram login above passkey and maps widget callback data', async () => {
    const loginTelegramWeb = vi.fn().mockResolvedValue({});
    const onSuccess = vi.fn();
    const client = {
      snapshot: { state: 'connected', selected: { id: 'node-a' }, trustedNodes: [] },
      auth: { isPasskeySupported: () => false, hasPasskeyCredential: false },
      connect: vi.fn(),
      loginPassword: vi.fn(),
      loginTelegramWeb,
      loginWithPasskey: vi.fn(),
    };
    const { rerender } = render(
      <LoginScreen client={client as never} audience="admin" fixtureMode={false} onSuccess={onSuccess} telegramBotUsername="AvariKeysBot" />,
    );
    await waitFor(() => expect(document.querySelector('script[data-telegram-login="AvariKeysBot"]')).toBeInTheDocument());
    const script = document.querySelector('script[data-telegram-login="AvariKeysBot"]');
    expect(script?.getAttribute('data-onauth')).toBe('__avariTelegramAuth(user)');
    const telegram = screen.getByTestId('telegram-login');
    const passkey = screen.getByTestId('passkey-login');
    expect(Boolean(telegram.compareDocumentPosition(passkey) & Node.DOCUMENT_POSITION_FOLLOWING)).toBe(true);
    const callback = (window as Window & { __avariTelegramAuth?: (user: Record<string, unknown>) => Promise<void> }).__avariTelegramAuth;
    expect(callback).toBeTypeOf('function');
    await callback?.({ id: 132058094, first_name: 'Admin', auth_date: 1700000000, hash: 'abc', ignored: null });
    expect(loginTelegramWeb).toHaveBeenCalledWith({ id: '132058094', first_name: 'Admin', auth_date: '1700000000', hash: 'abc' });
    expect(onSuccess).toHaveBeenCalledTimes(1);

    rerender(<LoginScreen client={client as never} audience="admin" fixtureMode onSuccess={onSuccess} />);
    expect(screen.getByTestId('telegram-login-button')).toBeDisabled();
    expect(screen.getByTestId('passkey-login')).toBeDisabled();
  });

  it('OperationCard renders pending_authority handoff with payload and poll/audit affordances', () => {
    const client = {
      tracker: { poll: vi.fn(), fetchAudit: vi.fn().mockResolvedValue({ entries: [] }) },
      auth: { hasPermission: () => true },
      isSessionAccepted: () => true,
    };
    render(
      <OperationCard
        client={client as never}
        operation={{
          operationId: 'op-handoff-1',
          cluster: 'cluster-synthetic',
          kind: 'admin',
          action: 'membership:write',
          title: 'Изменение membership operator-1',
          targetId: 'operator-1',
          ownerId: 'cluster',
          status: 'AcceptedLocally',
          createdAt: '2026-12-22T00:00:00.000Z',
          updatedAt: '2026-12-22T00:00:00.000Z',
          serverResult: {
            pending_authority: {
              type: 'membership',
              authority_required: true,
              signing_payload: { subject: 'operator-1', version: 1, status: 'Pending' },
            },
          },
        }}
      />,
    );
    expect(screen.getByTestId('pending-authority-notice')).toHaveTextContent('Ожидает подписи authority');
    expect(screen.getByTestId('authority-handoff')).toHaveTextContent('"subject": "operator-1"');
    expect(screen.getByTestId('poll-operation')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Аудит' })).toBeInTheDocument();
  });

  it('ClusterArchitecture shows node availability, names and installed protocols on hover', () => {
    render(
      <ClusterArchitecture
        clusterName="cluster-synthetic"
        nodes={[
          { id: 'node-a', name: 'Entry A', role: 'Entry', status: 'available', installed: ['awg', 'Hysteria 2'] },
          { id: 'node-b', name: 'Exit B', role: 'Exit', status: 'unavailable', installed: ['Mieru'], error: 'Нет ответа' },
        ]}
      />,
    );
    expect(screen.getByRole('heading', { name: 'Архитектура' })).toBeInTheDocument();
    expect(screen.getByTestId('architecture-item-node-a')).toHaveTextContent('Entry A');
    expect(screen.getByTestId('architecture-item-node-a')).toHaveTextContent('Доступен');
    expect(screen.getByTestId('architecture-item-node-b')).toHaveTextContent('Exit B');
    expect(screen.getByTestId('architecture-item-node-b')).toHaveTextContent('Недоступен');
    expect(screen.getByTestId('architecture-panel')).toHaveTextContent('AmneziaWG');
    expect(screen.queryByTestId('architecture-tooltip-node-b')).not.toBeInTheDocument();

    fireEvent.mouseEnter(screen.getByTestId('architecture-node-node-b'));
    const tooltip = screen.getByTestId('architecture-tooltip-node-b');
    expect(tooltip).toHaveTextContent('Exit B');
    expect(tooltip).toHaveTextContent('Недоступен');
    expect(tooltip).toHaveTextContent('Mieru');
    expect(screen.getByTestId('architecture-panel')).toHaveTextContent('Нет ответа');
    fireEvent.mouseLeave(screen.getByTestId('architecture-node-node-b'));
    expect(screen.queryByTestId('architecture-tooltip-node-b')).not.toBeInTheDocument();

    fireEvent.focus(screen.getByTestId('architecture-node-node-b'));
    expect(screen.getByTestId('architecture-tooltip-node-b')).toBeInTheDocument();
    expect(screen.getByTestId('architecture-node-node-b')).toHaveAttribute('aria-describedby');
  });

  it('ClusterArchitecture renders an explicit empty state', () => {
    render(<ClusterArchitecture nodes={[]} />);
    expect(screen.getByText('Ноды кластера не найдены')).toBeInTheDocument();
  });

  it('encodeQr builds UTF-8 matrices and reports configurations beyond QR capacity', () => {
    const short = encodeQr('hello');
    expect(short?.size).toBe(29);
    expect(short?.path.startsWith('M')).toBe(true);
    expect(encodeQr('{"protocol":"Hysteria 2","note":"Привет"}')).not.toBeNull();
    expect(encodeQr('x'.repeat(3000))).toBeNull();
  });

  it('ConfigExportSheet reveals the profile QR only on explicit action and hides it again', async () => {
    const secret = JSON.stringify({ token: 'secret-token-123', endpoint: '198.51.100.10:443' });
    const client = {
      exportProfileConfig: vi.fn().mockResolvedValue({
        bytes: new TextEncoder().encode(secret),
        owner: { id: 'node-a' },
        version: 3,
        contentType: 'application/json',
      }),
    };
    render(
      <ConfigExportSheet
        client={client as never}
        profile={{ id: 'p-laptop', name: 'MacBook Pro', owner_id: 'node-a', protocol: 'AmneziaWG' }}
        open
        onClose={() => undefined}
      />,
    );
    await waitFor(() => expect(screen.getByTestId('export-ready')).toBeInTheDocument());
    expect(screen.queryByTestId('config-qr')).not.toBeInTheDocument();
    const toggle = screen.getByTestId('config-qr-toggle');
    expect(toggle).toHaveAttribute('aria-expanded', 'false');

    fireEvent.click(toggle);
    const qr = await screen.findByTestId('config-qr');
    const image = within(qr).getByRole('img', { name: 'QR-код конфигурации профиля MacBook Pro' });
    expect(image.querySelector('path')?.getAttribute('d')).toMatch(/^M/);
    expect(qr).not.toHaveTextContent('secret-token-123');
    expect(toggle).toHaveAttribute('aria-expanded', 'true');

    fireEvent.click(toggle);
    expect(screen.queryByTestId('config-qr')).not.toBeInTheDocument();
    expect(toggle).toHaveAttribute('aria-expanded', 'false');
  });

  it('ConfigExportSheet shows a clear fallback when configuration is too large for a QR code', async () => {
    const client = {
      exportProfileConfig: vi.fn().mockResolvedValue({
        bytes: new TextEncoder().encode('x'.repeat(3000)),
        owner: { id: 'node-a' },
        version: 1,
        contentType: 'application/octet-stream',
      }),
    };
    render(
      <ConfigExportSheet
        client={client as never}
        profile={{ id: 'p-large', name: 'Large', owner_id: 'node-a', protocol: 'Mieru' }}
        open
        onClose={() => undefined}
      />,
    );
    await waitFor(() => expect(screen.getByTestId('export-ready')).toBeInTheDocument());
    fireEvent.click(screen.getByTestId('config-qr-toggle'));
    expect(await screen.findByTestId('config-qr-error')).toHaveTextContent(/слишком большая для QR-кода/);
    expect(screen.getByRole('button', { name: /Скачать файл/ })).toBeInTheDocument();
  });
});
