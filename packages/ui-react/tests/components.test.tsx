import { fireEvent, render, screen } from '@testing-library/react';
import { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { ConfirmDialog, EmptyState, Icon, IconSprite, Notice, OperationCard, Sheet, StatusBadge, ThemeSwitch } from '../src';

describe('shared UI components', () => {
  it('renders accessible status text and icons without relying on color', () => {
    render(<><IconSprite /><StatusBadge status="Pending" /><StatusBadge status="Conflict" /><StatusBadge status="Forbidden" /></>);
    expect(screen.getByText('Ожидает узел-владелец')).toBeInTheDocument();
    expect(screen.getByText('Конфликт версии')).toBeInTheDocument();
    expect(screen.getByText('Отказ прав')).toBeInTheDocument();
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

  it('OperationCard renders pending_authority handoff with payload and poll/audit affordances', () => {
    const client = {
      tracker: { poll: vi.fn(), fetchAudit: vi.fn().mockResolvedValue({ entries: [] }) },
      auth: { hasGrant: () => true },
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
});
