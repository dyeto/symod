import * as M from "@radix-ui/react-dropdown-menu";
import type { ReactNode } from "react";
import { cn } from "@/lib/utils";

export interface MenuItem {
  label: string;
  onSelect: () => void;
  danger?: boolean;
  /** A line above the item. */
  separated?: boolean;
}

/** A dropdown of actions, opened from a trigger (a "…" button). */
export function Menu({ trigger, items, ariaLabel }: { trigger: ReactNode; items: MenuItem[]; ariaLabel: string }) {
  return (
    <M.Root modal={false}>
      <M.Trigger asChild aria-label={ariaLabel}>
        {trigger}
      </M.Trigger>
      <M.Portal>
        <M.Content align="end" sideOffset={4} className="z-50 min-w-40 rounded-md border bg-surface p-1 shadow-lg">
          {items.map((it) => (
            <div key={it.label}>
              {it.separated && <M.Separator className="my-1 h-px bg-border" />}
              <M.Item
                onSelect={it.onSelect}
                className={cn(
                  "flex cursor-pointer items-center rounded px-2 py-1.5 text-[13px] outline-none select-none data-[highlighted]:bg-surface-2",
                  it.danger && "text-danger",
                )}
              >
                {it.label}
              </M.Item>
            </div>
          ))}
        </M.Content>
      </M.Portal>
    </M.Root>
  );
}
