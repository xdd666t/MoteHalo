import { registerI18nNamespace } from "@motehalo/core-i18n";

export const domainZhCN = {
  webdav: {
    providers: {
      jianguoyun: {
        label: "坚果云",
        hint: "请在坚果云「账户信息 → 安全选项」生成第三方应用专用密码",
      },
      nextcloud: {
        label: "Nextcloud",
        hint: "请替换为你的公网 HTTPS 域名与用户名路径",
      },
      koofr: {
        label: "Koofr",
        hint: "请在 Koofr Account → Preferences → Password 中生成 App Password",
      },
      infinicloud: {
        label: "InfiniCLOUD",
        hint: "请在 My Page 开启 Apps Connection 并获取专用连接密码",
      },
    },
    validation: {
      protocol: "WebDAV 服务地址需以 https:// 或 http:// 开头",
      embeddedCredentials: "请勿在 URL 中直接嵌入账号或密码",
      queryOrHash: "WebDAV 服务地址不应包含查询参数或锚点",
      invalidUrl: "WebDAV 服务地址格式无效",
    },
  },
} as const;

registerI18nNamespace({
  ns: "domain",
  zhCN: domainZhCN,
  loadEnUS: () => import("./en-US"),
});
