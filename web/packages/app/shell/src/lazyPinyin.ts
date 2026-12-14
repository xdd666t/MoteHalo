type PinyinFn = (
  text: string,
  options?: { readonly toneType?: "none"; readonly type?: "array"; readonly pattern?: "first" },
) => string[];

// 极小内置常用界面汉字拼音表（<1 KB），保障冷启动与同步检索无需阻塞加载 296 KB pinyin-pro 词典。
const BUILTIN_CHAR_PINYIN: Readonly<Record<string, string>> = {
  引: "yin", 擎: "qing", 中: "zhong", 心: "xin", 音: "yin", 视: "shi", 频: "pin",
  系: "xi", 统: "tong", 工: "gong", 具: "ju", 箱: "xiang", 羊: "yang", 毛: "mao",
  雷: "lei", 达: "da", 设: "she", 置: "zhi", 文: "wen", 档: "dang", 件: "jian",
  图: "tu", 像: "xiang", 总: "zong", 览: "lan", 配: "pei", 额: "e", 度: "du",
  账: "zhang", 号: "hao", 代: "dai", 理: "li", 指: "zhi", 纹: "wen", 日: "ri",
  志: "zhi", 备: "bei", 份: "fen", 终: "zhong", 端: "duan", 口: "kou",
  环: "huan", 境: "jing", 变: "bian", 量: "liang", 解: "jie", 除: "chu", 占: "zhan",
  用: "yong", 释: "shi", 放: "fang", 强: "qiang", 制: "zhi", 删: "shan", 网: "wang",
  速: "su", 任: "ren", 务: "wu", 栏: "lan", 胶: "jiao", 囊: "nang", 签: "qian",
  到: "dao", 免: "mian", 费: "fei", 切: "qie", 换: "huan", 刷: "shua", 新: "xin",
  多: "duo", 开: "kai", 实: "shi", 例: "li", 窗: "chuang", 监: "jian", 控: "kong",
  性: "xing", 能: "neng", 进: "jin", 程: "cheng", 透: "tou", 处: "chu", 保: "bao",
  险: "xian", 策: "ce", 略: "lue", 恢: "hui", 复: "fu", 诊: "zhen", 断: "duan",
  外: "wai", 观: "guan", 主: "zhu", 题: "ti", 更: "geng", 自: "zi", 启: "qi",
  常: "chang", 规: "gui", 编: "bian", 导: "dao", 入: "ru", 出: "chu", 密: "mi",
  钥: "yao", 池: "chi", 群: "qun", 组: "zu", 标: "biao", 全: "quan", 局: "ju",
  搜: "sou", 索: "suo", 历: "li", 史: "shi", 回: "hui", 收: "shou", 站: "zhan",
};

let cachedPinyinFn: PinyinFn | null = null;
let loadingPromise: Promise<boolean> | null = null;

/** 按需动态加载完整 pinyin-pro 词典（拆分为独立延迟 chunk，不进入首屏包）。 */
export function ensurePinyinLoaded(): Promise<boolean> {
  if (cachedPinyinFn) return Promise.resolve(true);
  if (!loadingPromise) {
    loadingPromise = import("pinyin-pro")
      .then((mod) => {
        cachedPinyinFn = (text, options) => {
          const out = mod.pinyin(text, { ...options, type: "array" });
          return Array.isArray(out) ? out : [String(out)];
        };
        return true;
      })
      .catch(() => false);
  }
  return loadingPromise;
}

/** 同步提取全文拼音与首字母缩写（优先已加载完整词典，冷态使用零开销内置表）。 */
export function toPinyinTokensSync(label: string): { readonly full: string; readonly initials: string } {
  if (cachedPinyinFn) {
    const full = cachedPinyinFn(label, { toneType: "none", type: "array" }).join("");
    const initials = cachedPinyinFn(label, { pattern: "first", toneType: "none", type: "array" }).join("");
    return { full, initials };
  }
  let full = "";
  let initials = "";
  for (const ch of label) {
    const py = BUILTIN_CHAR_PINYIN[ch];
    if (py) {
      full += py;
      initials += py[0]!;
    } else if (/[a-zA-Z0-9]/.test(ch)) {
      const low = ch.toLowerCase();
      full += low;
      initials += low;
    }
  }
  return { full, initials };
}
