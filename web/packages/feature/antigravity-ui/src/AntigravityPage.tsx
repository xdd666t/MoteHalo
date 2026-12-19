import React from "react";
import { AIStoreBoundary, StandardPlatformWorkbench } from "@motehalo/ai-workbench";
import { AgyCliProvider } from "./cli/useAgyCliInstaller";

export const AntigravityPage: React.FC = () => (
  <AIStoreBoundary>
    <AgyCliProvider>
      <StandardPlatformWorkbench platform="antigravity" />
    </AgyCliProvider>
  </AIStoreBoundary>
);
