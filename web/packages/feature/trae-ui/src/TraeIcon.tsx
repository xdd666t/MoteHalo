import React from "react";
import type { PlatformIconProps } from "@motehalo/ai-sdk";

export const TraeIcon: React.FC<PlatformIconProps> = ({ size = 16, className }) => (
  <svg
    width={size}
    height={size}
    viewBox="-1.2 -1.2 26.4 26.4"
    fill="currentColor"
    fillRule="evenodd"
    className={className}
    aria-hidden="true"
    data-platform-icon="trae"
  >
    <path d="M24 20.541H3.428v-3.426H0V3.4h24V20.54zM3.428 17.115h17.144V6.827H3.428v10.288zm8.573-5.196l-2.425 2.424-2.424-2.424 2.424-2.424 2.425 2.424zm6.857-.001l-2.424 2.423-2.425-2.423 2.425-2.425 2.424 2.425z" />
  </svg>
);
