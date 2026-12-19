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

export function createShellStore(env: AppEnvironment): ShellStore {
  let disposed = false;
  const isDisposed = () => disposed;
  const pinnedTracker = createShellPinnedTracker(env);

  const store = createStore<ShellStoreState>()((set, get) =>
    createShellStoreInitialState({ env, pinnedTracker, isDisposed, set, get }),
  );

  const hydrateLocalTrace = (): void => {
    hydrateShellLocalTrace(env, store, pinnedTracker);
  };

  hydrateLocalTrace();
  const unsubs = bindShellStoreSubscriptions(env, store, pinnedTracker, hydrateLocalTrace);
  void bootstrapShellHostStatus(env, store, isDisposed, hydrateLocalTrace);

  return Object.assign(store, {
    dispose: () => {
      if (disposed) return;
      disposed = true;
      for (const unsub of unsubs) {
        unsub();
      }
    },
  });
}
