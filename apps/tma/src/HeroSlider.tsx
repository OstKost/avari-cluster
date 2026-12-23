import { useRef, useState } from 'react';
import { Icon, StatusBadge } from '@avari/ui-react';
import { protocolDisplayName, type Profile } from '@avari/client-sdk';

interface HeroSliderProps {
  profiles: Profile[];
  index: number;
  onIndexChange: (index: number) => void;
  onExport: (profile: Profile) => void;
  onCreate: () => void;
}

const SWIPE_THRESHOLD = 72;
const FLICK_VELOCITY = 0.5;
const FLICK_MIN_DISTANCE = 24;

export function HeroSlider({ profiles, index, onIndexChange, onExport, onCreate }: HeroSliderProps) {
  const total = profiles.length;
  const safeIndex = total > 0 ? Math.min(Math.max(index, 0), total - 1) : 0;
  const current = profiles[safeIndex];
  const [dragX, setDragX] = useState(0);
  const [dragging, setDragging] = useState(false);
  const dragRef = useRef<{ x: number; y: number; time: number; axis: 'x' | 'y' | null } | null>(null);

  if (!current) return null;

  const go = (delta: number) => {
    if (total <= 1) return;
    onIndexChange(((safeIndex + delta) % total + total) % total);
  };

  const handlePointerDown = (event: React.PointerEvent<HTMLDivElement>) => {
    if (total <= 1) return;
    if (event.pointerType === 'mouse' && event.button !== 0) return;
    if ((event.target as HTMLElement).closest('button,a,input,select,textarea')) return;
    dragRef.current = { x: event.clientX, y: event.clientY, time: Date.now(), axis: null };
    try {
      event.currentTarget.setPointerCapture(event.pointerId);
    } catch {
      // Pointer capture is best-effort; dragging still works without it.
    }
  };

  const handlePointerMove = (event: React.PointerEvent<HTMLDivElement>) => {
    const drag = dragRef.current;
    if (!drag) return;
    const deltaX = event.clientX - drag.x;
    const deltaY = event.clientY - drag.y;
    if (!drag.axis) {
      if (Math.abs(deltaX) < 5 && Math.abs(deltaY) < 5) return;
      drag.axis = Math.abs(deltaY) > Math.abs(deltaX) ? 'y' : 'x';
      if (drag.axis === 'x') setDragging(true);
    }
    if (drag.axis !== 'x') return;
    setDragX(deltaX);
  };

  const finishPointer = (event: React.PointerEvent<HTMLDivElement>) => {
    const drag = dragRef.current;
    if (!drag) return;
    dragRef.current = null;
    try {
      if (event.currentTarget.hasPointerCapture(event.pointerId)) {
        event.currentTarget.releasePointerCapture(event.pointerId);
      }
    } catch {
      // Ignore release failures.
    }
    const cancelled = event.type === 'pointercancel';
    const deltaX = cancelled ? 0 : event.clientX - drag.x;
    const elapsed = Math.max(Date.now() - drag.time, 1);
    const velocity = Math.abs(deltaX) / elapsed;
    const horizontal = drag.axis === 'x';
    setDragging(false);
    setDragX(0);
    if (horizontal && (Math.abs(deltaX) >= SWIPE_THRESHOLD || (velocity >= FLICK_VELOCITY && Math.abs(deltaX) >= FLICK_MIN_DISTANCE))) {
      go(deltaX < 0 ? 1 : -1);
    }
  };

  const trackStyle = {
    transform: `translate3d(${-safeIndex * 100}%, 0, 0) translateX(${dragX}px)`,
  };

  return (
    <section className="av-card av-card--glass lk-hero tma-hero" aria-label={`Активные подключения: ${safeIndex + 1} из ${total}`} data-testid="tma-hero-slider">
      <span className="av-sr-only" aria-live="polite">
        {`Подключение ${safeIndex + 1} из ${total}: ${current.name}, ${protocolDisplayName(current.protocol)}, ${current.route}`}
      </span>
      <div className="lk-hero__stage">
        <div
          className={`lk-hero__viewport${dragging ? ' is-dragging' : ''}`}
          role="group"
          aria-roledescription="карусель"
          aria-label="Активные подключения"
          tabIndex={total > 1 ? 0 : undefined}
          onKeyDown={(event) => {
            if (event.key === 'ArrowLeft') {
              event.preventDefault();
              go(-1);
            } else if (event.key === 'ArrowRight') {
              event.preventDefault();
              go(1);
            }
          }}
          onPointerDown={handlePointerDown}
          onPointerMove={handlePointerMove}
          onPointerUp={finishPointer}
          onPointerCancel={finishPointer}
        >
          <div className={`lk-hero__track${dragging ? ' is-dragging' : ''}`} style={trackStyle}>
            {profiles.map((profile, slideIndex) => {
              const active = slideIndex === safeIndex;
              return (
                <article
                  key={profile.id}
                  className="lk-hero__slide"
                  data-testid={`tma-hero-${profile.id}`}
                  aria-roledescription="слайд"
                  aria-label={`${slideIndex + 1} из ${total}`}
                  aria-hidden={!active}
                  inert={!active}
                >
                  <div className="lk-hero__body" style={{ paddingInline: 0 }}>
                    <div className="av-row av-between av-row--nowrap">
                      <span className="av-eyebrow">Активное подключение</span>
                      <StatusBadge status={profile.status} />
                    </div>
                    <div>
                      <h2 className="lk-hero__title">
                        {profile.name} · {protocolDisplayName(profile.protocol)} · {profile.route}
                      </h2>
                      <p className="av-muted av-small">Узел-владелец {profile.owner_id} · {profile.server ?? '—'}</p>
                    </div>
                    <div className="lk-hero__meta">
                      <span><Icon name="globe" className="av-icon--sm" />{profile.server ?? '—'}</span>
                      <span><Icon name="clock" className="av-icon--sm" />обновлено {profile.updated_at ? new Date(profile.updated_at).toLocaleString('ru-RU') : '—'}</span>
                      <span><Icon name="server" className="av-icon--sm" />Owner {profile.owner_id}</span>
                    </div>
                    <div className="lk-hero__actions">
                      <button type="button" className="av-btn av-btn--primary" onClick={() => onExport(profile)}>Получить конфигурацию</button>
                      <button type="button" className="av-btn av-btn--ghost" onClick={onCreate}>Создать ещё</button>
                    </div>
                  </div>
                </article>
              );
            })}
          </div>
        </div>
      </div>
      {total > 1 ? (
        <div className="lk-hero__footer">
          <button type="button" className="lk-hero__nav lk-hero__nav--prev" aria-label="Предыдущее подключение" onClick={() => go(-1)}>
            <Icon name="chevron-left" />
          </button>
          <span className="tma-hero__mid">
            <span className="lk-hero__dots" aria-hidden="true">
              {profiles.map((profile, dotIndex) => (
                <span key={profile.id} className={`lk-hero__dot${dotIndex === safeIndex ? ' is-active' : ''}`} />
              ))}
            </span>
            <span className="lk-hero__count">{safeIndex + 1} / {total}</span>
          </span>
          <button type="button" className="lk-hero__nav lk-hero__nav--next" aria-label="Следующее подключение" onClick={() => go(1)}>
            <Icon name="chevron-right" />
          </button>
        </div>
      ) : null}
    </section>
  );
}
