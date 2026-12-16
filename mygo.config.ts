import { defineConfig } from "mygo-cli";

export default defineConfig({
  name: "Mote",
  identifier: "io.github.xdd666t.mote",
  version: "0.2.32",
  devUrl: "http://localhost:5180",
  devCommand: "pnpm --dir web dev",
  buildCommand: "pnpm --dir web build",
  frontendDist: "web/dist",
  updates: {
    publicKey: "rSB3JocicMPxXRCkFQHBkwEpj/HimjuaxzILOyetyG4=",
    github: "xdd666t/mote",
  },
});
