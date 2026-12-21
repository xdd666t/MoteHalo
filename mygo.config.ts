import { defineConfig } from "mygo-cli";

export default defineConfig({
  name: "MoteHalo",
  identifier: "io.github.xdd666t.motehalo",
  version: "0.2.59",
  devUrl: "http://localhost:5180",
  devCommand: "pnpm --dir web dev",
  buildCommand: "pnpm --dir web build",
  frontendDist: "web/dist",
  updates: {
    publicKey: "rSB3JocicMPxXRCkFQHBkwEpj/HimjuaxzILOyetyG4=",
    github: "xdd666t/MoteHalo",
  },
});
