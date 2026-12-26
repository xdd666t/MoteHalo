import React from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, render, screen } from "@testing-library/react";
import {
  createScopedStoreContext,
  createStore,
  useScopedStore,
  type DisposableStoreApi,
} from "../scopedStore";

interface CounterState {
  readonly count: number;
  readonly label: string;
  readonly inc: () => void;
  readonly setLabel: (label: string) => void;
}

function makeCounterStore(onDispose?: () => void): DisposableStoreApi<CounterState> {
  const store = createStore<CounterState>()((set) => ({
    count: 0,
    label: "init",
    inc: () => set((s) => ({ count: s.count + 1 })),
    setLabel: (label) => set({ label }),
  }));
  return Object.assign(store, { dispose: onDispose });
}

const CounterCtx = createScopedStoreContext<CounterState, DisposableStoreApi<CounterState>>(
  "CounterStore",
);

afterEach(() => {
  cleanup();
});

describe("scopedStore (Zustand Vanilla Scoped Store primitives)", () => {
  it("isolates store instances per mount and calls dispose() on unmount", () => {
    const disposeA = vi.fn();
    const disposeB = vi.fn();

    const Harness: React.FC<{ readonly onDispose: () => void; readonly testId: string }> = ({
      onDispose,
      testId,
    }) => {
      const store = useScopedStore(() => makeCounterStore(onDispose));
      return (
        <CounterCtx.Provider store={store}>
          <CountReadout testId={testId} />
        </CounterCtx.Provider>
      );
    };

    const CountReadout: React.FC<{ readonly testId: string }> = ({ testId }) => {
      const count = CounterCtx.useSelector((s) => s.count);
      const inc = CounterCtx.useSelector((s) => s.inc);
      return (
        <button type="button" data-testid={testId} onClick={inc}>
          {count}
        </button>
      );
    };

    const { unmount } = render(
      <>
        <Harness onDispose={disposeA} testId="a" />
        <Harness onDispose={disposeB} testId="b" />
      </>,
    );

    act(() => {
      screen.getByTestId("a").click();
    });
    expect(screen.getByTestId("a").textContent).toBe("1");
    expect(screen.getByTestId("b").textContent).toBe("0");

    unmount();
    expect(disposeA).toHaveBeenCalledTimes(1);
    expect(disposeB).toHaveBeenCalledTimes(1);
  });

  it("re-renders only subscribed slice consumers and supports useShallowSelector", () => {
    const countRenders = vi.fn();
    const labelRenders = vi.fn();
    const pairRenders = vi.fn();
    const store = makeCounterStore();

    const CountView: React.FC = () => {
      countRenders();
      const count = CounterCtx.useSelector((s) => s.count);
      return <span data-testid="count">{count}</span>;
    };

    const LabelView: React.FC = () => {
      labelRenders();
      const label = CounterCtx.useSelector((s) => s.label);
      return <span data-testid="label">{label}</span>;
    };

    const ShallowView: React.FC = () => {
      pairRenders();
      const { label } = CounterCtx.useShallowSelector((s) => ({ label: s.label }));
      return <span data-testid="shallow-label">{label}</span>;
    };

    render(
      <CounterCtx.Provider store={store}>
        <CountView />
        <LabelView />
        <ShallowView />
      </CounterCtx.Provider>,
    );

    expect(countRenders).toHaveBeenCalledTimes(1);
    expect(labelRenders).toHaveBeenCalledTimes(1);
    expect(pairRenders).toHaveBeenCalledTimes(1);

    act(() => {
      store.getState().inc();
    });

    expect(screen.getByTestId("count").textContent).toBe("1");
    expect(countRenders).toHaveBeenCalledTimes(2);
    expect(labelRenders).toHaveBeenCalledTimes(1);
    expect(pairRenders).toHaveBeenCalledTimes(1);

    act(() => {
      store.getState().setLabel("next");
    });

    expect(screen.getByTestId("label").textContent).toBe("next");
    expect(screen.getByTestId("shallow-label").textContent).toBe("next");
    expect(countRenders).toHaveBeenCalledTimes(2);
    expect(labelRenders).toHaveBeenCalledTimes(2);
    expect(pairRenders).toHaveBeenCalledTimes(2);
  });

  it("throws a descriptive error when consumed outside its Provider", () => {
    const BadConsumer: React.FC = () => {
      CounterCtx.useSelector((s) => s.count);
      return null;
    };
    expect(() => render(<BadConsumer />)).toThrow(
      "CounterStore must be used inside its Provider",
    );
  });

  it("defers activate() until commit, stays leak-free under StrictMode, and cleans up on unmount", () => {
    const activate = vi.fn();
    const deactivate = vi.fn();
    activate.mockImplementation(() => deactivate);

    const Harness: React.FC = () => {
      const store = useScopedStore(() => ({
        ...makeCounterStore(),
        activate,
      }));
      return (
        <CounterCtx.Provider store={store}>
          <span data-testid="ready">ok</span>
        </CounterCtx.Provider>
      );
    };

    const { unmount } = render(
      <React.StrictMode>
        <Harness />
      </React.StrictMode>,
    );
    expect(screen.getByTestId("ready").textContent).toBe("ok");
    // StrictMode runs effect -> cleanup -> effect; active count must always equal 1
    expect(activate).toHaveBeenCalledTimes(2);
    expect(deactivate).toHaveBeenCalledTimes(1);

    unmount();
    expect(deactivate).toHaveBeenCalledTimes(2);
  });
});
