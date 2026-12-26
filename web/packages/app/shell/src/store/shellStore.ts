import type { AppEnvironment } from "@motehalo/app-desktop-ipc";
import { createStore } from "@motehalo/core-foundation";
import { createShellStoreInitialState } from "./shellStoreActions";
import {
  bindShellStoreSubscriptions,
  bootstrapShellHostStatus,
  hydrateShellLocalTrace,
} from "./shellStoreLifecycle";
import {
  createShellPinnedTracker,
  type ShellStore,
  type ShellStoreState,
} from "./shellStoreTypes";

export {
  getDefaultRouteMeta,
  isSidebarHidden,
  isSidebarRail,
  selectSideNavItems,
  selectSideNavSections,
  selectVisibleBottomPinnedRouteIds,
  selectVisiblePinnedRouteIds,
  ShellStoreContext,
  type ShellStore,
  type ShellStoreState,
} from "./shellStoreTypes";

export function createShellStore(
  env: AppEnvironment,
  opts?: { readonly deferEffects?: boolean },
): ShellStore {
  let disposed = false;
  let active = false;
  let runSeq = 0;
  let unsubs: Array<() => void> = [];
  const isDisposed = () => disposed;
  const pinnedTracker = createShellPinnedTracker(env);

  const store = createStore<ShellStoreState>()((set, get) =>
    createShellStoreInitialState({ env, pinnedTracker, isDisposed, set, get }),
  );

  const hydrateLocalTrace = (): void => {
    hydrateShellLocalTrace(env, store, pinnedTracker);
  };

  hydrateLocalTrace();

  const deactivate = (): void => {
    if (!active && disposed) return;
    active = false;
    disposed = true;
    runSeq += 1;
    const toClear = unsubs;
    unsubs = [];
    for (const unsub of toClear) {
      unsub();
    }
  };

  const activate = (): (() => void) => {
    if (active) return deactivate;
    active = true;
    disposed = false;
    const currentRun = ++runSeq;
    hydrateLocalTrace();
    unsubs = bindShellStoreSubscriptions(env, store, pinnedTracker, hydrateLocalTrace);
    void bootstrapShellHostStatus(
      env,
      store,
      () => disposed || runSeq !== currentRun,
      hydrateLocalTrace,
    );
    return deactivate;
  };

  if (!opts?.deferEffects) {
    activate();
  }

  return Object.assign(store, {
    activate,
    dispose: deactivate,
  });
}
