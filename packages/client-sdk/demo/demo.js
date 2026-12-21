import { AvariClient, MemoryStorage } from '../src/index.ts';
import { createFixtureFetch, FIXTURE_CONFIG } from '../src/fixtures/index.ts';

const handle = createFixtureFetch({ persist: false });
const client = new AvariClient({
  cluster: FIXTURE_CONFIG.cluster,
  pinnedRegistryKeyHex: FIXTURE_CONFIG.pinnedRegistryKeyHex,
  seedUrls: FIXTURE_CONFIG.seedUrls,
  fetch: handle.fetch,
  storage: new MemoryStorage(),
  sessionStorage: new MemoryStorage(),
});

const $ = (id) => document.getElementById(id);
const banner = $('banner');
const log = $('log');
let selectedOperationId = null;

function say(text) {
  banner.textContent = text;
  log.textContent = `${new Date().toLocaleTimeString('ru-RU')} ${text}\n${log.textContent}`;
}

function renderSnapshot() {
  const snapshot = client.snapshot;
  const api = $('api');
  api.innerHTML = '';
  const badge = document.createElement('span');
  badge.className = `av-badge av-badge--${snapshot.state === 'connected' ? 'success' : snapshot.state === 'offline' ? 'danger' : 'warning'}`;
  badge.textContent = `${snapshot.state} · API Node: ${snapshot.selected?.id ?? '—'}`;
  api.appendChild(badge);
  const pinned = document.createElement('span');
  pinned.className = 'av-badge av-badge--info';
  pinned.textContent = snapshot.pinnedNodeId ? `закреплён ${snapshot.pinnedNodeId}` : 'ручной выбор не закреплён';
  api.appendChild(pinned);
  for (const probe of snapshot.probes) {
    const item = document.createElement('span');
    item.className = 'av-badge av-badge--neutral';
    item.textContent = `${probe.id}: ${probe.ok ? `${Math.round(probe.rttMs ?? 0)} мс` : probe.error ?? 'недоступен'}`;
    api.appendChild(item);
  }
  if (snapshot.state === 'switch-offered' && snapshot.candidate) {
    const button = document.createElement('button');
    button.type = 'button';
    button.className = 'av-btn av-btn--primary av-btn--sm';
    button.textContent = `Подтвердить переключение на ${snapshot.candidate.id}`;
    button.addEventListener('click', async () => {
      const result = await client.confirmSwitch(snapshot.candidate.id);
      if (result.ok && result.session === 'reauth-required') {
        client.auth.clear();
        say(`Связь восстановлена через ${result.nodeId}. Сессия Node-локальна: требуется повторный вход. Черновик и OperationID сохранены.`);
      } else if (result.ok) {
        say(`Переключение подтверждено: ${result.nodeId}. VPN-профиль и Owner не менялись.`);
      } else {
        say(`Переключение не удалось: ${result.error ?? 'ошибка'}`);
      }
      renderAll();
    });
    api.appendChild(button);
  }
  const session = $('session');
  session.textContent = client.auth.session
    ? `Сессия: ${client.auth.session.actorId} · ${client.auth.session.role} · Node ${client.auth.session.nodeId} · принята: ${client.isSessionAccepted() ? 'да' : 'нет'}`
    : 'Сессия не создана';
  $('login').disabled = !client.snapshot.selected;
  $('create').disabled = !client.isSessionAccepted();
  $('fail').disabled = !client.snapshot.selected;
}

function renderProfiles(profiles) {
  const root = $('profiles');
  root.innerHTML = '';
  if (profiles.length === 0) {
    const empty = document.createElement('p');
    empty.className = 'av-muted';
    empty.textContent = 'Профилей пока нет.';
    root.appendChild(empty);
    return;
  }
  for (const profile of profiles) {
    const item = document.createElement('div');
    item.className = 'demo-item';
    const title = document.createElement('strong');
    title.textContent = `${profile.name} · ${profile.protocol} · ${profile.route}`;
    const meta = document.createElement('div');
    meta.className = 'av-small av-muted';
    meta.textContent = `Owner ${profile.owner_id} · статус ${profile.status} · версия ${profile.version}`;
    item.append(title, meta);
    const exportButton = document.createElement('button');
    exportButton.type = 'button';
    exportButton.className = 'av-btn av-btn--secondary av-btn--sm';
    exportButton.textContent = 'Получить конфигурацию с Owner';
    exportButton.addEventListener('click', async () => {
      try {
        const result = await client.exportProfileConfig(profile);
        say(`Конфигурация ${profile.id} получена напрямую с ${result.owner.id}: ${result.bytes.byteLength} байт, версия ${result.version}. Секрет не сохраняется в demo.`);
      } catch (error) {
        say(`Экспорт ${profile.id}: ${error instanceof Error ? error.message : 'ошибка'}`);
      }
    });
    item.appendChild(exportButton);
    root.appendChild(item);
  }
}

function renderOperations() {
  const root = $('operations');
  root.innerHTML = '';
  const records = client.tracker.list();
  if (records.length === 0) {
    const empty = document.createElement('p');
    empty.className = 'av-muted';
    empty.textContent = 'Операций пока нет.';
    root.appendChild(empty);
  }
  for (const record of records) {
    const item = document.createElement('div');
    item.className = 'demo-item';
    const title = document.createElement('strong');
    title.textContent = `${record.title} · ${record.status}`;
    const meta = document.createElement('div');
    meta.className = 'av-small av-muted';
    meta.textContent = `OperationID ${record.operationId} · Node ${record.lastNodeId ?? '—'} · Audit ${record.auditId ?? '—'}`;
    item.append(title, meta);
    const poll = document.createElement('button');
    poll.type = 'button';
    poll.className = 'av-btn av-btn--secondary av-btn--sm';
    poll.textContent = 'Проверить статус';
    poll.addEventListener('click', async () => {
      const next = await client.tracker.poll(record.operationId);
      say(`Операция ${record.operationId}: ${next.status}`);
      renderAll();
    });
    item.appendChild(poll);
    root.appendChild(item);
  }
  const drafts = client.tracker.listDrafts();
  const draftNote = $('draft');
  if (drafts.length > 0 && draftNote && !draftNote.dataset.restored) {
    draftNote.value = String(drafts[0].payload.name ?? draftNote.value);
    draftNote.dataset.restored = '1';
  }
  $('resume').disabled = !client.isSessionAccepted() || records.length === 0;
}

async function renderAll() {
  renderSnapshot();
  renderOperations();
  if (client.isSessionAccepted()) {
    try {
      const response = await client.api.listProfiles();
      renderProfiles(response.profiles);
    } catch (error) {
      say(`Список профилей: ${error instanceof Error ? error.message : 'ошибка'}`);
    }
  } else {
    renderProfiles([]);
  }
}

client.subscribeSelector(renderSnapshot);
client.subscribeOperations(renderOperations);
$('draft').addEventListener('input', (event) => {
  client.tracker.saveDraft({
    id: 'demo-draft',
    kind: 'profile',
    action: 'create',
    payload: { name: event.target.value, protocol: 'AmneziaWG', password: 'never-saved' },
  });
  say('Черновик сохранён без секретов.');
});

$('connect').addEventListener('click', async () => {
  try {
    const snapshot = await client.connect();
    say(`Registry проверен; выбран ${snapshot.selected?.id} с минимальным RTT (${Math.round(snapshot.probes.find((p) => p.id === snapshot.selected?.id)?.rttMs ?? 0)} мс).`);
  } catch (error) {
    say(`Подключение: ${error instanceof Error ? error.message : 'ошибка'}`);
  }
  renderAll();
});

$('login').addEventListener('click', async () => {
  try {
    await client.loginPassword('admin@avari', 'admin-pass');
    say('Вход выполнен: сессия Node-локальна, CSRF получен.');
  } catch (error) {
    say(`Вход: ${error instanceof Error ? error.message : 'ошибка'}`);
  }
  renderAll();
});

$('create').addEventListener('click', async () => {
  try {
    const draftName = $('draft').value || 'Профиль из demo';
    const operation = await client.api.createProfile({
      name: draftName,
      ownerId: client.snapshot.selected?.id ?? 'node-a',
      protocol: 'AmneziaWG',
      route: 'Direct',
    });
    selectedOperationId = operation.operationId;
    client.tracker.deleteDraft('demo-draft');
    say(`Команда принята: ${operation.status}. OperationID ${operation.operationId}. Черновик удалён.`);
  } catch (error) {
    say(`Создание: ${error instanceof Error ? error.message : 'ошибка'}`);
  }
  renderAll();
});

$('fail').addEventListener('click', async () => {
  handle.controller.failNode('node-a', true);
  const snapshot = await client.reportFailure(new Error('demo outage'));
  if (snapshot.state === 'connected') {
    const second = await client.reportFailure(new Error('demo outage'));
    say(second.state === 'switch-offered'
      ? `Подтверждённый отказ через ${second.consecutiveFailures} проверки. Предложен ${second.candidate?.id}; автоматической смены нет.`
      : 'Отказ зафиксирован; резервный Node не найден.');
  }
  renderAll();
});

$('resume').addEventListener('click', async () => {
  const lastId = selectedOperationId ?? client.tracker.list()[0]?.operationId;
  if (!lastId) return;
  const before = client.tracker.get(lastId)?.operationId;
  const result = await client.tracker.resumeAfterSwitch(lastId);
  say(`Продолжение операции: ${result.status}; OperationID ${result.operationId}${before === result.operationId ? ' сохранён' : ' изменился'}. Черновик: ${client.tracker.getDraft('demo-draft') ? 'сохранён' : 'нет'}.`);
  renderAll();
});

renderAll();
