import { type ReactNode, useEffect, useRef, useState } from "react";

/** A button that opens a short list of less common actions. Picking one closes it. */
export function MoreMenu({ children }: { children: ReactNode }) {
  const [open, setOpen] = useState(false);
  const menu = useRef<HTMLDivElement>(null);
  const button = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    if (!open) return;
    const onPointer = (e: PointerEvent) => {
      if (!menu.current?.contains(e.target as Node)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      setOpen(false);
      button.current?.focus();
    };
    document.addEventListener("pointerdown", onPointer);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("pointerdown", onPointer);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  return (
    <div ref={menu} className="relative">
      <button
        ref={button}
        type="button"
        aria-expanded={open}
        onClick={() => setOpen((o) => !o)}
        className="rounded-lg border border-[#6f7789] px-3 py-2 text-sm text-[#e8eaef] hover:border-[#e2b14a]"
      >
        More <span aria-hidden>▾</span>
      </button>
      {open && (
        <div
          onClick={() => setOpen(false)}
          className="absolute right-0 z-20 mt-2 w-52 overflow-hidden rounded-lg border border-[#6f7789] bg-[#16181f] py-1 shadow-xl"
        >
          {children}
        </div>
      )}
    </div>
  );
}

export const menuItem = "block w-full px-4 py-2 text-left text-sm text-[#e8eaef] hover:bg-[#2a2e38] disabled:opacity-40";
