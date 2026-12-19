import React, { useMemo } from "react";
import * as Select from "@radix-ui/react-select";
import { Check, ChevronDown } from "lucide-react";
import { cn } from "./cn";
import { MOTE_OVERLAY_Z } from "./overlay/overlayStack";

const EMPTY_VALUE_SENTINEL = "__mote_select_empty__";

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

export interface MoteSelectOption {
  readonly value: string;
  readonly label: React.ReactNode;
  readonly disabled?: boolean;
}

function encodeValue(raw: string): string {
  return raw === "" ? EMPTY_VALUE_SENTINEL : raw;
}

function decodeValue(encoded: string): string {
  return encoded === EMPTY_VALUE_SENTINEL ? "" : encoded;
}

function extractOptionsFromChildren(children: React.ReactNode): MoteSelectOption[] {
  const result: MoteSelectOption[] = [];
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
        });
      }
    });
  };
  visit(children);
  return result;
}

export interface MoteSelectChangeEvent {
  readonly target: { readonly value: string; readonly name: string };
  readonly currentTarget: { readonly value: string; readonly name: string };
}

export interface MoteSelectProps {
  readonly value?: string | number;
  readonly defaultValue?: string | number;
  readonly options?: readonly MoteSelectOption[];
  readonly onValueChange?: (value: string) => void;
  readonly onChange?: (event: MoteSelectChangeEvent) => void;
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
 * 支持声明式 options 数组与标准 <option> 子节点双写法，透明兼容空字符串选项值，与 MoteInput 严格等高。
 */
export const MoteSelect: React.FC<MoteSelectProps> = ({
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
          "mote-focus-ring inline-flex w-full items-center justify-between gap-2 rounded-[10px] pl-3 pr-2.5 text-left font-medium transition-colors",
          compact ? "h-8 text-xs" : "h-9 text-[13px]",
          disabled ? "cursor-not-allowed opacity-45" : "cursor-pointer hover:border-[var(--mote-border-strong)]",
          className,
        )}
        style={{
          backgroundColor: "var(--mote-surface-subtle)",
          color: "var(--mote-text-primary)",
          border: "1px solid var(--mote-border)",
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
            style={{ color: "var(--mote-text-tertiary)" }}
          />
        </Select.Icon>
      </Select.Trigger>

      <Select.Portal>
        <Select.Content
          position="popper"
          sideOffset={4}
          collisionPadding={8}
          className={cn(
            "mote-popover-surface max-h-[280px] min-w-[var(--radix-select-trigger-width)] overflow-hidden rounded-[12px] p-1",
            MOTE_OVERLAY_Z.modalPopover,
          )}
          style={{
            backgroundColor: "var(--mote-surface)",
            color: "var(--mote-text-primary)",
            border: "1px solid var(--mote-border)",
            boxShadow: "var(--mote-shadow-float)",
            transformOrigin: "var(--radix-select-content-transform-origin)",
          }}
        >
          <Select.Viewport className="flex flex-col gap-0.5">
            {resolvedOptions.map((opt) => (
              <Select.Item
                key={encodeValue(opt.value)}
                value={encodeValue(opt.value)}
                disabled={opt.disabled}
                className={cn(
                  "relative flex select-none items-center justify-between gap-2 rounded-[8px] py-1.5 pl-2.5 pr-7 text-xs font-medium outline-none transition-colors",
                  opt.disabled
                    ? "cursor-not-allowed opacity-45"
                    : "cursor-pointer data-[highlighted]:bg-[var(--mote-surface-subtle)] data-[state=checked]:text-[var(--mote-accent)]",
                )}
              >
                <Select.ItemText>{opt.label}</Select.ItemText>
                <Select.ItemIndicator className="absolute right-2 inline-flex items-center">
                  <Check size={12} style={{ color: "var(--mote-accent)" }} />
                </Select.ItemIndicator>
              </Select.Item>
            ))}
          </Select.Viewport>
        </Select.Content>
      </Select.Portal>
    </Select.Root>
  );
};

export const MoteSelectRoot = Select.Root;
export const MoteSelectTrigger = Select.Trigger;
export const MoteSelectContent = Select.Content;
export const MoteSelectItem = Select.Item;
export const MoteSelectValue = Select.Value;
