import React, { useMemo } from "react";
import * as Select from "@radix-ui/react-select";
import { Check, ChevronDown } from "lucide-react";
import { cn } from "./cn";
import { MOTEHALO_OVERLAY_Z } from "./overlay/overlayStack";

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
      value={encodedValue}
      defaultValue={encodedDefault}
      onValueChange={handleValueChange}
      disabled={disabled}
      name={name}
    >
      <Select.Trigger
        id={id}
        title={title}
        aria-label={ariaLabel}
        data-testid={testId}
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
          position="popper"
          sideOffset={4}
          collisionPadding={8}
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
                    : "cursor-pointer data-[highlighted]:bg-[var(--motehalo-surface-subtle)] data-[state=checked]:text-[var(--motehalo-accent)]",
                )}
              >
                <span className="min-w-0 flex-1 truncate">
                  <Select.ItemText>{opt.label}</Select.ItemText>
                </span>
                <Select.ItemIndicator className="absolute right-2 inline-flex items-center">
                  <Check size={12} style={{ color: "var(--motehalo-accent)" }} />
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
