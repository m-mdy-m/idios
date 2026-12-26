import { useEffect, useRef, useState } from 'react';
import { Check, Palette } from 'lucide-react';
import { BUILTIN_WEB_THEMES } from '@/lib/themes';
import type { CustomWebTheme } from '@/types/idios';

interface Props {
  selected: string;
  custom?: Record<string, CustomWebTheme>;
  onSelect: (id: string) => void;
}

/** Top-bar theme switcher. Selection is saved to the local IDIOS config. */
export function ThemeMenu({ selected, custom, onSelect }: Props) {
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const onPointer = (event: PointerEvent) => { if (!rootRef.current?.contains(event.target as Node)) setOpen(false); };
    const onKey = (event: KeyboardEvent) => { if (event.key === 'Escape') setOpen(false); };
    window.addEventListener('pointerdown', onPointer);
    window.addEventListener('keydown', onKey);
    return () => { window.removeEventListener('pointerdown', onPointer); window.removeEventListener('keydown', onKey); };
  }, [open]);

  const items = [
    ...BUILTIN_WEB_THEMES.map((item) => ({ id: item.id, name: item.name, bg: item.swatch[0], accent: item.swatch[2] })),
    ...Object.entries(custom ?? {}).map(([id, item]) => ({ id, name: item.name, bg: item.background, accent: item.accent })),
  ];

  return <div className="theme-menu" ref={rootRef}>
    <button type="button" className="unix-icon-button" onClick={() => setOpen((value) => !value)} aria-expanded={open} aria-label="Change theme" title="Theme"><Palette size={16} /></button>
    {open && <div className="theme-menu__popover" role="group" aria-label="Color themes">
      {items.map((item) => <button type="button" key={item.id} aria-pressed={item.id === selected} onClick={() => onSelect(item.id)}>
        <span className="theme-menu__swatch" style={{ background: item.bg, color: item.accent }} aria-hidden="true" />
        <span>{item.name}</span>
        {item.id === selected && <Check size={13} />}
      </button>)}
    </div>}
  </div>;
}
