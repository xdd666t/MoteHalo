import React from "react";
import { AIStoreBoundary, StandardPlatformWorkbench } from "@motehalo/ai-workbench";
import { CodexCliPageAlert } from "./cli/CodexCliPageAlert";
import { CodexDegradeHost } from "./degrade/CodexDegradeHost";
import { CodexRevProxyHost } from "./revproxy/CodexRevProxyHost";

export const CodexPage: React.FC = () => (
  <AIStoreBoundary>
    <div className="relative flex h-full w-full flex-col overflow-hidden">
      <CodexCliPageAlert />
      <div className="min-h-0 flex-1 overflow-hidden">
        <StandardPlatformWorkbench platform="codex" />
      </div>
      <CodexDegradeHost />
      <CodexRevProxyHost />
    </div>
  </AIStoreBoundary>
);
