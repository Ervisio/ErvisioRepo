import type { IconName } from "../ui/index.ts";

const browsers = [["Edg", "Edge"], ["OPR/", "Opera"], ["SamsungBrowser/", "Samsung Internet"], ["Vivaldi/", "Vivaldi"], ["FxiOS/", "Firefox"], ["Firefox/", "Firefox"], ["CriOS/", "Chrome"], ["Chrome/", "Chrome"], ["Safari/", "Safari"]] as const;
const systems = [["Android", "Android"], ["iPhone", "iPhone"], ["iPad", "iPad"], ["Windows", "Windows"], ["CrOS", "ChromeOS"], ["Mac OS", "macOS"], ["Linux", "Linux"]] as const;
const icons: Record<string, IconName> = { Windows: "windows", macOS: "apple", iPhone: "apple", iPad: "apple", Linux: "linux" };

/** What a User-Agent says about a device, in words a person knows; a program that is no browser keeps its own name. */
export function parseUserAgent(ua: string): { browser?: string; system?: string; program?: string; icon: IconName } {
  if (!ua.startsWith("Mozilla/")) return { program: ua.split(/[\s/]/)[0] || undefined, icon: "terminal" };
  const browser = browsers.find(([mark]) => ua.includes(mark))?.[1];
  const system = systems.find(([mark]) => ua.includes(mark))?.[1];
  return { browser, system, icon: (system && icons[system]) ?? "globe" };
}
