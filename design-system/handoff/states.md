# Состояния интерфейса

Единый словарь состояний Avari Cluster. Состояние всегда различается текстом; цвет и иконка его дополняют, но не заменяют. Долгоживущие проблемы и подтверждённые результаты остаются в контексте; toast используется только для кратких подтверждений.

## Сводная таблица

| Состояние | Где применяется | Разметка / класс / data | Текст (пример) | Действие | ARIA / live | Где показывать |
|---|---|---|---|---|---|---|
| **loading** | Списки, карточки, шторки, кнопки, мониторинг, TMA/Mobile | `.av-skeleton` (3 `span`, `aria-label="Загрузка …"`); `.av-btn__spinner` + disabled-кнопка; `.mb-loading`, `.dt-banner__spinner`; `[data-*-loading]` | «Загрузка…», «Проверяем…», «Проверяю…», «Запрашиваем конфигурацию…» | Ожидание; блокировать повторное действие | `aria-busy="true"` при необходимости; `role="status"` для текста ожидания; `aria-hidden="true"` у декоративного спиннера | Inline: skeleton сохраняет геометрию; если > 400 ms — добавить текст ожидания. Toast не использовать |
| **empty** | Списки ключей/профилей, заявки, операции, история, пустая зона | `.av-state-card`; `[data-key-empty]` + `[data-empty-title]`/`[data-empty-text]`; `.dt-zone__empty`; `.ad-history` | «Ключей пока нет», «Активных аварий нет», «В этом разделе пока нет ключей» | Создать/добавить (primary) или пояснить, где создать | Обычный текст; заголовок/причина/действие читаются последовательно | Inline: заглушка в контексте блока |
| **no-results** | Фильтры вкладок, поиск (админка/Desktop), палитра команд | `[data-key-empty]` (динамический текст); `.ad-search-empty`; `.dt-palette__empty`; `[data-key-reset]` | «По выбранному фильтру ключей нет», «Ничего не найдено» | Сбросить фильтр / «Показать все» / изменить запрос; фокус возвращается на вкладку/поле | `role="status"` при динамической смене; фокус на кнопке сброса/вкладке | Inline рядом с фильтром/списком |
| **error** | Загрузка списка, действие, получение конфигурации, недоступный Owner, ошибка сохранения | `.av-notice--danger`; `.av-state-card` (danger-иконка); `.av-error` (поля); `.tma-offline`/`.dt-banner--danger` для связи; `.mb-result` | «Не удалось загрузить ключи», «Узел-владелец недоступен», «Операция не применена» | «Повторить», «Закрыть»; сохранить введённые значения | `role="alert"` для критической/новой ошибки; `aria-live` не дублирует; `aria-invalid`/`aria-describedby` у поля | Inline в контексте; toast не заменяет ошибку |
| **stale** | Данные при обрыве связи, после смены API-узла, устаревшее доверие/кэш | `.is-stale` / `[data-*-freshness].is-stale`; `.av-notice--warning`; `.av-badge--warning`; бейдж «Устаревшие данные»; `data-dt-freshness` | «Устаревшие данные · 14:30», «Данные могут быть устаревшими · последняя синхронизация 14:30» | «Повторить проверку», «Обновить»; критические действия disabled с причиной | `role="status"` у пометки свежести; время и источник озвучиваются текстом | Inline: пометка у данных + баннер/строка свежести |
| **offline** | Потеря связи с API в TMA/Mobile/Desktop; Web ЛК/админка — индикатор связи + баннер/notice | `.tma-offline[role="alert"]` (`[data-tma-offline]`), `.mb-banner` (`[data-mb-offline]`), `.dt-banner--danger` (`#dt-banners`), `.lk-api`/`.ad-api` с красной точкой; `.is-offline` | «Соединение с API-узлом потеряно», «Нет связи с API-узлами», «Узел A не отвечает» | «Переключить на Узел B» (через подтверждение), «Повторить проверку», «Выбрать узел» | `role="alert"` для баннера обрыва; фокус на основном действии при появлении; статусная строка/индикатор дублируют текстом | Inline: постоянный баннер под шапкой; не toast |
| **partial** | Часть данных/узлов недоступна, но остальное работает; часть TMA/Мобильных экранов | `.av-notice--warning`; `.ad-health-row` с недоступным узлом; `.tma-monitor-card`/`.mb-server-list` с текстом «Недоступен»; доступные блоки остаются | «Часть данных недоступна», «Узел недоступен · остальные данные актуальны», «Доступно 2 из 3» | «Повторить проверку»/обновить недоступный блок; не скрывать доступные блоки | Блок с ошибкой читается текстом; статус обновляется без перехвата фокуса (`aria-live="polite"`) | Inline: локально в недоступном блоке/строке |
| **success** | Успешное действие, подтверждённая оплата, выдача конфигурации, восстановление связи | `.av-notice--success`; `.av-badge--success`; `.dt-banner--success`; `.tma-offline--success`; `.ad-result-notice`; `[data-*-result]` | «Применено», «Конфигурация готова», «Оплата одобрена», «Связь восстановлена» | «Закрыть»/«Скрыть» (где уместно); следующее действие | `role="status"` (`aria-live="polite"`); результат действия — постоянный блок с `tabindex="-1"` и переводом фокуса | Inline: постоянный результат/бейдж; toast — только как краткое дополнение |
| **confirmed** | Результат критического действия/подтверждения: операция применена, роль изменена, матрица сохранена, заявка одобрена | `[data-result-notice]` (`.ad-result-notice`), `.dt-op-card` + `.dt-result[role="status"][tabindex="-1"]`, `.dt-op-stage.is-done`, `.av-notice--success`, `.mb-result` | «Операция применена», «Роль изменена», «Матрица сохранена», «Заявка одобрена»; для операции — этапы и Owner/версия | «Закрыть»/«Повторить»/«Открыть каскад»; результат остаётся до следующего действия | `role="status"`, `tabindex="-1"`, фокус на результате; `#dt-live`/`aria-live` объявляет | Inline: постоянная карточка/блок результата; toast не заменяет |
| **pending** | Ожидание узла-владельца, одобрения администратора, проверки оплаты, операции Pending | `.av-badge--warning`; `.av-notice--warning`; `[data-key-state="pending"]`; `.dt-op-stage.is-pending`/`is-warning`; `.is-pending` | «Ожидает узел-владелец», «Ожидает одобрения», «На проверке», «Ожидает Owner» | «Проверить статус», «Проверить снова»; не показывать как применённое | Текст + иконка/точка; live-обновление через `role="status"` без ложного success | Inline: бейдж/notice в карточке/шторке; toast не использовать |
| **draft** | Ключ/профиль сверх лимита роли «Стандарт» (6) | `[data-key-state="draft"]`; `.av-badge--info`; `.av-notice`; в TMA — режим «Авто/Вручную» + результат черновика | «Черновик · ожидает одобрения», «Черновик создан» | «Отменить черновик» (где предусмотрено) или ожидание; конфигурация недоступна до одобрения | Текст статуса; disabled-действия с причиной | Inline: карточка + результат шторки |
| **archived** | Отключённые/удалённые ключи после смены роли или истечения, история | `[data-key-state="archived"]`; `.av-badge--neutral`; приглушённая карточка `.av-key-card[data-key-state="archived"]`; `.av-tab` «Архив» | «Архив», «Отключён 18 дек, 09:12», «Причина: смена роли» | Только «Детали» (история); восстановление и конфигурация недоступны | Статус и причина текстом; действия отсутствуют, а не спрятаны | Inline: карточка/строка списка |
| **disabled** | Недоступное действие из-за прав, связи, устаревшего доверия, лимита, отсутствия Owner | `disabled` / `aria-disabled="true"` на `.av-btn`; `.av-input:disabled`; `.muted`/приглушение; причина в `.av-notice--warning`/`.ad-issue__note`/`[data-dt-critical-reason]` | Причина рядом: «Нет связи с API», «Требуется актуальное доверие», «Доступно после одобрения» | Объяснить условие; при восстановлении связи/доверия включить | `disabled` у нативной кнопки; `aria-describedby` на причину; не полагаться только на `opacity` | Inline: рядом с элементом/в note; не toast |
| **submitting** | Отправка формы, сохранение, применение, вход/привязка, переключение | Кнопка `disabled` + `.av-btn__spinner`/текст; `.av-btn__spinner` в админке (`[data-btn-spinner]`); `.tma-mode-panel`; `[data-pay-form]` submit | «Отправляем…», «Сохраняем…», «Проверяем…», «На проверке», «Применяется…» | Блокировать повторную отправку; после результата — confirmed/success/error | `aria-busy="true"` на форме/кнопке при необходимости; спиннер `aria-hidden="true"` | Inline на кнопке/в форме; результат — отдельным блоком |

## Правила выбора между inline и toast

1. **Inline обязательно:** загрузка списка/блока, пусто, нет результатов, ошибка, stale/offline/partial, pending/draft/archived/disabled, подтверждённый результат критического действия, ожидание Owner. Эти состояния остаются в контексте и содержат причину/время/действие.
2. **Toast допустим только:** краткое подтверждение («Скопировано», «Данные обновлены», «Роль изменена», «Тема: Light»), автозакрытие 2,4–3,4 с, не перекрывает действие; `role="status" aria-live="polite"`.
3. **Toast не заменяет:** ошибку, постоянное ожидание, offline-баннер, результат операции, подтверждение оплаты. Если действие меняет работоспособность/доступ — постоянный результат обязателен.
4. **Live-регионы:** новая критическая ошибка/обрыв — `role="alert"`; статус/результат/свежесть — `role="status"`/`aria-live="polite"`; не дублировать одно сообщение в двух live-областях.
5. **Фокус:** после результата действия фокус переводится на постоянный результат (`tabindex="-1"`) или на следующее логическое действие; при открытии шторки — на `[data-autofocus]`/первое действие; при закрытии — обратно на триггер; в подтверждениях начальный фокус — на безопасном действии.

## Разметка-минимум для частых состояний

```html
<!-- loading -->
<div class="av-skeleton" role="status" aria-label="Загрузка ключей"><span></span><span></span><span></span></div>
<button class="av-btn av-btn--secondary" type="button" disabled><span class="av-btn__spinner" aria-hidden="true"></span>Проверяем…</button>

<!-- empty / no-results -->
<div class="av-state-card" data-key-empty hidden>
  <svg class="av-icon" aria-hidden="true"><use href="#i-key"></use></svg>
  <strong data-empty-title>В этом разделе пока нет ключей</strong>
  <p data-empty-text>Создайте ключ, чтобы он появился здесь.</p>
  <button class="av-btn av-btn--primary av-btn--sm" type="button" data-key-reset hidden>Показать все</button>
</div>

<!-- error (inline) -->
<div class="av-notice av-notice--danger" role="alert">
  <svg class="av-icon" aria-hidden="true"><use href="#i-alert"></use></svg>
  <div><strong>Не удалось загрузить ключи</strong>Проверьте соединение с API и повторите запрос.</div>
</div>

<!-- stale -->
<span class="av-badge av-badge--warning" data-tma-freshness>Устаревшие данные · 14:30</span>
<div class="av-notice av-notice--warning" role="status">
  <div><strong>Данные могут быть устаревшими</strong>Последняя синхронизация 14:30.</div>
</div>

<!-- pending / draft / archived key cards -->
<article class="av-key-card" data-key-state="pending">…<span class="av-badge av-badge--warning">Ожидает узел-владелец</span>…</article>
<article class="av-key-card" data-key-state="draft">…<span class="av-badge av-badge--info">Черновик · ожидает одобрения</span>…</article>
<article class="av-key-card" data-key-state="archived">…<span class="av-badge av-badge--neutral">Архив</span>…</article>

<!-- confirmed result -->
<div class="av-notice av-notice--success" role="status" tabindex="-1" data-result-notice>
  <div><strong data-result-title>Операция применена</strong><span data-result-text>Узел Owner подтвердил версию.</span></div>
</div>

<!-- disabled + причина -->
<button class="av-btn av-btn--primary" type="button" disabled aria-describedby="critical-reason">Переключить Exit</button>
<p class="av-note" id="critical-reason">Нет связи с API — действие недоступно до восстановления связи.</p>
```

## Привязка к контурам

| Контур | Где искать состояния |
|---|---|
| Web ЛК | `personal-cabinet.html` / `ui-kit.html`: загрузка/пусто/ошибка карточек ключей, pending, draft, archived, шторки config/pending/details/pay, статус оплаты `[data-pay-status]`; `states` в `ui-kit.html` |
| Web Admin | `admin.html` / `admin-ui-kit.html`: зоны мониторинга, заявки, пользователи (поиск «Ничего не найдено»), роли (подтверждение матрицы), ключи/профили (pending/draft/archived), операции/биллинг, результат в `[data-result-notice]` |
| TMA | `tma.html`: загрузка/обновление мониторинга, фильтр ключей и пустой фильтр, черновик сверх лимита, архив, offline/восстановление, ожидание Owner, результат переключения/оплаты; см. [tma-spec.md](../tma-spec.md) |
| Desktop Admin | `desktop.html`: loading кнопок/проверок, пустые фильтры, ошибка/конфликт операции, pending/Conflict, stale/offline, устаревшее доверие, подтверждённый результат `.dt-result`; см. [desktop-spec.md](../desktop-spec.md) |
| Mobile Client (черновик) | `mobile.html`: ready/loading/done/owner-down, пустой/архив/ожидание, offline/восстановление, вход/ошибка поля; см. [mobile-spec.md](../mobile-spec.md) |
