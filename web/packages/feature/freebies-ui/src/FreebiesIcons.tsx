import React from "react";
import {
  Activity,
  KeyRound,
  Radar,
  ShieldCheck,
} from "lucide-react";

interface IconProps {
  readonly size?: number;
  readonly strokeWidth?: number;
}

export const FreebiesRadarIcon: React.FC<IconProps> = ({ size = 18, strokeWidth = 1.8 }) => (
  <Radar size={size} strokeWidth={strokeWidth} />
);

export const OverviewIcon: React.FC<IconProps> = ({ size = 15, strokeWidth = 1.8 }) => (
  <Activity size={size} strokeWidth={strokeWidth} />
);

export const KeyVaultIcon: React.FC<IconProps> = ({ size = 15, strokeWidth = 1.8 }) => (
  <KeyRound size={size} strokeWidth={strokeWidth} />
);

export const ShieldPolicyIcon: React.FC<IconProps> = ({ size = 15, strokeWidth = 1.8 }) => (
  <ShieldCheck size={size} strokeWidth={strokeWidth} />
);
