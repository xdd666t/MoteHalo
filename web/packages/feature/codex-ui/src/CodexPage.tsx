import React from "react";
import { AIStoreBoundary, StandardPlatformWorkbench } from "@mote/ai-workbench";
import { CodexDegradeHost } from "./degrade/CodexDegradeHost";
import { CodexRevProxyHost } from "./revproxy/CodexRevProxyHost";

export const CodexPage: React.FC = () => (
  <AIStoreBoundary>
    <div className="relative h-full w-full overflow-hidden">
      <StandardPlatformWorkbench platform="codex" />
      <CodexDegradeHost />
      <CodexRevProxyHost />
    </div>
  </AIStoreBoundary>
);
