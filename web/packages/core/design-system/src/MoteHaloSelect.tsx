import React, { useCallback, useLayoutEffect, useMemo, useRef, useState } from "react";
import * as Select from "@radix-ui/react-select";
import { Check, ChevronDown } from "lucide-react";
import { cn } from "./cn";
import { MOTEHALO_OVERLAY_Z, useMoteHaloEscapeLayer } from "./overlay/overlayStack";

const EMPTY_VALUE_SENTINEL = "__motehalo_select_empty__";

function ensureRadixSelectDomApis(): void {
  if (typeof Element === "undefined") return;
  const proto: Partial<Element> = Element.prototype;
  if (typeof proto.hasPointerCapture !== "function") {
    proto.hasPointerCapture = () => false;
  }
  if (typeof proto.releasePointerCapture !== "function") {
    proto.releasePointerCapture = () => {};
  }
  if (typeof proto.scrollIntoView !== "function") {
    proto.scrollIntoView = () => {};
  }
}

export interface MoteHaloSelectOption {
  readonly value: string;
  readonly label: React.ReactNode;
  readonly disabled?: boolean;
  readonly title?: string;
}

function encodeValue(raw: string): string {
  return raw === "" ? EMPTY_VALUE_SENTINEL : raw;
}

function decodeValue(encoded: string): string {
  return encoded === EMPTY_VALUE_SENTINEL ? "" : encoded;
}

function extractOptionsFromChildren(children: React.ReactNode): MoteHaloSelectOption[] {
  const result: MoteHaloSelectOption[] = [];
  const visit = (nodes: React.ReactNode) => {
    React.Children.forEach(nodes, (child) => {
      if (!React.isValidElement(child)) return;
      if (child.type === React.Fragment) {
        visit((child.props as { children?: React.ReactNode }).children);
        return;
      }
      if (child.type === "option") {
        const props = child.props as React.OptionHTMLAttributes<HTMLOptionElement>;
        const rawVal =
          props.value !== undefined
            ? String(props.value)
            : typeof props.children === "string" || typeof props.children === "number"
              ? String(props.children)
              : "";
        result.push({
          value: rawVal,
          label: props.children ?? rawVal,
          disabled: Boolean(props.disabled),
          title: props.title,
        });
      }
    });
  };
  visit(children);
  return result;
}

export interface MoteHaloSelectChangeEvent {
  readonly target: { readonly value: string; readonly name: string };
  readonly currentTarget: { readonly value: string; readonly name: string };
}

export interface MoteHaloSelectProps {
  readonly value?: string | number;
  readonly defaultValue?: string | number;
  readonly open?: boolean;
  readonly onOpenChange?: (open: boolean) => void;
  readonly options?: readonly MoteHaloSelectOption[];
  readonly onValueChange?: (value: string) => void;
  readonly onChange?: (event: MoteHaloSelectChangeEvent) => void;
  readonly compact?: boolean;
  readonly disabled?: boolean;
  readonly placeholder?: string;
  readonly className?: string;
  readonly style?: React.CSSProperties;
  readonly id?: string;
  readonly name?: string;
  readonly "aria-label"?: string;
  readonly "data-testid"?: string;
  readonly title?: string;
  readonly children?: React.ReactNode;
}

/**
 * 统一外观 Radix Select 封装（彻底告别 Windows WebView2 深色模式下原生白底下拉框）：
 * 支持声明式 options 数组与标准 <option> 子节点双写法，透明兼容空字符串选项值，与 MoteHaloInput 严格等高。
 */
export const MoteHaloSelect: React.FC<MoteHaloSelectProps> = ({
  value,
  defaultValue,
  open: controlledOpen,
  onOpenChange: controlledOnOpenChange,
  options,
  onValueChange,
  onChange,
  compact = false,
  disabled = false,
  placeholder,
  className,
  style,
  id,
  name,
  "aria-label": ariaLabel,
  "data-testid": testId,
  title,
  children,
}) => {
  ensureRadixSelectDomApis();

  const triggerRef = useRef<HTMLButtonElement | null>(null);
  const contentRef = useRef<HTMLDivElement | null>(null);
  const openingViaMouseRef = useRef(false);
  // @ephemeral-state: 下拉展开态纯瞬态控制，仅用于接入全局 LIFO Escape 栈，关闭即复位
  const [uncontrolledOpen, setUncontrolledOpen] = useState(false);
  const isOpen = controlledOpen !== undefined ? controlledOpen : uncontrolledOpen;

  const setOpenState = useCallback(
    (next: boolean) => {
      if (!next) {
        openingViaMouseRef.current = false;
      } else if (typeof document !== "undefined" && document.activeElement === triggerRef.current) {
        triggerRef.current?.blur();
      }
      if (controlledOpen === undefined) {
        setUncontrolledOpen(next);
      }
      controlledOnOpenChange?.(next);
    },
    [controlledOpen, controlledOnOpenChange],
  );

  // @radix-ui/react-select 会在 useEffect 中无条件调用 hideOthers(content, body) 给弹窗祖先挂 aria-hidden；
  // Select.Content 必须具备 tabIndex={-1} 才能在 useLayoutEffect 中真实接管焦点，否则移出触发器兜底。
  useLayoutEffect(() => {
    if (!isOpen || typeof document === "undefined") return;
    const contentEl = contentRef.current;
    if (contentEl) {
      if (!contentEl.contains(document.activeElement)) {
        contentEl.focus({ preventScroll: true });
      }
      if (document.activeElement && contentEl.contains(document.activeElement)) {
        return;
      }
    }
    const active = document.activeElement;
    if (active instanceof HTMLElement && (active === triggerRef.current || active.closest('[data-motehalo-overlay-layer="true"]'))) {
      active.blur();
    }
  }, [isOpen]);

  // 抢先在全局捕获阶段 LIFO Escape 栈登记，保证弹窗内按 1 次 Esc 仅收起下拉并将焦点还给触发器
  useMoteHaloEscapeLayer(isOpen && !disabled, () => {
    setOpenState(false);
    queueMicrotask(() => {
      if (triggerRef.current?.isConnected) {
        triggerRef.current.focus({ preventScroll: true });
      }
    });
  });

  const resolvedOptions = useMemo(
    () => (options ? [...options] : extractOptionsFromChildren(children)),
    [options, children],
  );

  const encodedValue = value !== undefined ? encodeValue(String(value)) : undefined;
  const encodedDefault = defaultValue !== undefined ? encodeValue(String(defaultValue)) : undefined;

  const handleValueChange = (nextEncoded: string) => {
    const nextRaw = decodeValue(nextEncoded);
    onValueChange?.(nextRaw);
    if (onChange) {
      const target = { value: nextRaw, name: name ?? "" };
      onChange({ target, currentTarget: target });
    }
  };

  return (
    <Select.Root
      open={isOpen}
      onOpenChange={setOpenState}
      value={encodedValue}
      defaultValue={encodedDefault}
      onValueChange={handleValueChange}
      disabled={disabled}
      name={name}
    >
      <Select.Trigger
        ref={triggerRef}
        id={id}
        title={title}
        aria-label={ariaLabel}
        data-testid={testId}
        onPointerDown={(e) => {
          openingViaMouseRef.current = !disabled && e.button === 0 && !e.ctrlKey && e.pointerType === "mouse";
        }}
        onClick={(e) => {
          if (openingViaMouseRef.current) {
            openingViaMouseRef.current = false;
            // 阻止 Radix SelectTrigger.onClick 在 pointerdown 展开并失焦后再次调用 currentTarget.focus()
            e.preventDefault();
          }
        }}
        onKeyDown={() => {
          openingViaMouseRef.current = false;
        }}
        className={cn(
          "motehalo-focus-ring inline-flex w-full items-center justify-between gap-2 rounded-[10px] pl-3 pr-2.5 text-left font-medium transition-colors",
          compact ? "h-8 text-xs" : "h-9 text-[13px]",
          disabled ? "cursor-not-allowed opacity-45" : "cursor-pointer hover:border-[var(--motehalo-border-strong)]",
          className,
        )}
        style={{
          backgroundColor: "var(--motehalo-surface-subtle)",
          color: "var(--motehalo-text-primary)",
          border: "1px solid var(--motehalo-border)",
          ...style,
        }}
      >
        <span className="min-w-0 flex-1 truncate">
          <Select.Value placeholder={placeholder} />
        </span>
        <Select.Icon asChild>
          <ChevronDown
            size={13}
            className="shrink-0"
            style={{ color: "var(--motehalo-text-tertiary)" }}
          />
        </Select.Icon>
      </Select.Trigger>

      <Select.Portal>
        <Select.Content
          ref={contentRef}
          tabIndex={-1}
          position="popper"
          sideOffset={4}
          collisionPadding={8}
          onEscapeKeyDown={(e) => {
            // 由全局 LIFO MoteHaloEscapeStack 统一接管，防止与外层弹窗双重触发
            e.preventDefault();
          }}
          className={cn(
            "motehalo-popover-surface max-h-[280px] min-w-[var(--radix-select-trigger-width)] max-w-[min(420px,calc(100vw-24px))] overflow-hidden rounded-[12px] p-1",
            MOTEHALO_OVERLAY_Z.modalPopover,
          )}
          style={{
            backgroundColor: "var(--motehalo-surface)",
            color: "var(--motehalo-text-primary)",
            border: "1px solid var(--motehalo-border)",
            boxShadow: "var(--motehalo-shadow-float)",
            transformOrigin: "var(--radix-select-content-transform-origin)",
          }}
        >
          <Select.Viewport className="flex flex-col gap-0.5">
            {resolvedOptions.map((opt) => (
              <Select.Item
                key={encodeValue(opt.value)}
                value={encodeValue(opt.value)}
                disabled={opt.disabled}
                title={opt.title}
                className={cn(
                  "relative flex min-w-0 select-none items-center justify-between gap-2 rounded-[8px] py-1.5 pl-2.5 pr-7 text-xs font-medium outline-none transition-colors",
                  opt.disabled
                    ? "cursor-not-allowed opacity-45"
                    : "cursor-pointer data-[highlighted]:bg-[var(--motehalo-surface-subtle)] data-[state=checked]:text-[var(--motehalo-accent-text)]",
                )}
              >
                <span className="min-w-0 flex-1 truncate">
                  <Select.ItemText>{opt.label}</Select.ItemText>
                </span>
                <Select.ItemIndicator className="absolute right-2 inline-flex items-center">
                  <Check size={12} style={{ color: "var(--motehalo-accent-text)" }} />
                </Select.ItemIndicator>
              </Select.Item>
            ))}
          </Select.Viewport>
        </Select.Content>
      </Select.Portal>
    </Select.Root>
  );
};

export const MoteHaloSelectRoot = Select.Root;
export const MoteHaloSelectTrigger = Select.Trigger;
export const MoteHaloSelectContent = Select.Content;
export const MoteHaloSelectItem = Select.Item;
export const MoteHaloSelectValue = Select.Value;
