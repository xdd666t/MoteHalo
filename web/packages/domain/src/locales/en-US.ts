export const domainEnUS = {
  webdav: {
    providers: {
      jianguoyun: {
        label: "Nutstore (Jianguoyun)",
        hint: "Generate an app-specific password under Account Info → Security Options.",
      },
      nextcloud: {
        label: "Nextcloud",
        hint: "Replace with your public HTTPS domain and username path.",
      },
      koofr: {
        label: "Koofr",
        hint: "Generate an App Password under Koofr Account → Preferences → Password.",
      },
      infinicloud: {
        label: "InfiniCLOUD",
        hint: "Enable Apps Connection in My Page and copy the dedicated app password.",
      },
    },
    validation: {
      protocol: "WebDAV server URL must start with https:// or http://.",
      embeddedCredentials: "Do not embed username or password directly in the URL.",
      queryOrHash: "WebDAV server URL must not include query parameters or hash fragments.",
      invalidUrl: "Invalid WebDAV server URL format.",
    },
  },
} as const;

export default domainEnUS;
