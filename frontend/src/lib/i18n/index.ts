import { derived, writable } from 'svelte/store';
import en from './en.json';
import ru from './ru.json';

export type Lang = 'en' | 'ru';
export type TranslationKey = keyof typeof en;

const locales: Record<Lang, Record<TranslationKey, string>> = {
  en,
  ru
};

const STORAGE_LANG_KEY = 'airoute_lang';

function detectInitialLang(): Lang {
  try {
    if (typeof localStorage !== 'undefined') {
      const saved = localStorage.getItem(STORAGE_LANG_KEY);
      if (saved === 'en' || saved === 'ru') {
        return saved;
      }
    }
  } catch {
    // Ignore localStorage access errors
  }

  try {
    if (typeof navigator !== 'undefined' && typeof navigator.language === 'string') {
      return navigator.language.toLowerCase().startsWith('ru') ? 'ru' : 'en';
    }
  } catch {
    // Ignore navigator errors
  }

  return 'en';
}

export const lang = writable<Lang>(detectInitialLang());

export function setLang(next: Lang): void {
  lang.set(next);
  try {
    if (typeof localStorage !== 'undefined') {
      localStorage.setItem(STORAGE_LANG_KEY, next);
    }
  } catch {
    // Ignore localStorage write errors
  }
}

export type TranslateFn = (key: TranslationKey, params?: Record<string, string | number>) => string;

export function formatTranslation(
  currentLang: Lang,
  key: TranslationKey,
  params?: Record<string, string | number>
): string {
  const dict = locales[currentLang] || locales.en;
  let template = dict[key] ?? locales.en[key] ?? key;
  if (!params) return template;
  for (const [k, v] of Object.entries(params)) {
    template = template.replace(new RegExp(`\\{${k}\\}`, 'g'), String(v));
  }
  return template;
}

export const t = derived(lang, ($lang): TranslateFn => {
  return (key, params) => formatTranslation($lang, key, params);
});

const EXACT_BACKEND_MAP_EN: Record<string, string> = {
  'Нет подходящих DNS': 'No suitable DNS',
  'Подбор отменён': 'Selection cancelled',
  'Проверка отменена': 'Probe cancelled',
  'Нет доступных шлюзов': 'No available gateways',
  'Обнаружен активный VPN / TUN': 'Active VPN / TUN detected',
  'Посторонние записи AI-доменов в hosts': 'Foreign AI domain entries in hosts',
  'Для Claude Desktop на Windows используйте kill-switch или системный прокси.':
    'For Claude Desktop on Windows, use kill-switch or system proxy.',
  'Активен системный VPN-туннель (0.0.0.0/0 или split 0.0.0.0/1). Режим hosts может перекрываться; используйте прокси-режим или добавьте AIRoute в исключения VPN.':
    'System VPN tunnel is active (0.0.0.0/0 or split 0.0.0.0/1). Hosts mode may be overridden; use Proxy Shield or add AIRoute to VPN exclusions.',
  'локальный адрес прокси не задан': 'Local proxy address is not set',
  'Claude Desktop не поддерживает отдельный per-app прокси-конфиг; используйте системный прокси или kill-switch':
    'Claude Desktop does not support per-app proxy config; use system proxy or kill-switch',
  'per-process firewall kill-switch сейчас поддерживается только на Windows; используйте fail-closed режим прокси':
    'per-process firewall kill-switch is currently supported on Windows only; use fail-closed proxy mode'
};

export function translateBackendMessage(msg: string, currentLang: Lang): string {
  if (!msg || currentLang === 'ru') return msg;

  const exact = EXACT_BACKEND_MAP_EN[msg];
  if (exact) return exact;

  if (msg.startsWith('DoH ошибка: ')) {
    return 'DoH error: ' + msg.slice('DoH ошибка: '.length);
  }
  if (msg.startsWith('Сторонний прокси в ')) {
    return 'Third-party proxy in ' + msg.slice('Сторонний прокси в '.length);
  }
  if (msg.startsWith('ошибка записи в hosts: ')) {
    return 'hosts write error: ' + msg.slice('ошибка записи в hosts: '.length);
  }
  if (msg.startsWith('ошибка очистки hosts: ')) {
    return 'hosts clear error: ' + msg.slice('ошибка очистки hosts: '.length);
  }
  if (msg.startsWith('неизвестное приложение: ')) {
    return 'unknown application: ' + msg.slice('неизвестное приложение: '.length);
  }
  if (msg.startsWith('запрос прав Администратора (UAC) отклонён или не удался: ')) {
    return 'Administrator privileges (UAC) request denied or failed: ' + msg.slice('запрос прав Администратора (UAC) отклонён или не удался: '.length);
  }
  if (msg.startsWith('не удалось создать правило брандмауэра (требуются права администратора): ')) {
    return 'failed to create firewall rule (administrator privileges required): ' + msg.slice('не удалось создать правило брандмауэра (требуются права администратора): '.length);
  }
  if (msg.startsWith('не удалось удалить правило брандмауэра ')) {
    return 'failed to remove firewall rule ' + msg.slice('не удалось удалить правило брандмауэра '.length);
  }

  const portBusyMatch = msg.match(/^Порт (.+) занят другим процессом$/);
  if (portBusyMatch) {
    return `Port ${portBusyMatch[1]} is in use by another process`;
  }

  const portBindMatch = msg.match(/^Не удалось занять локальный порт прокси (.+)\.$/);
  if (portBindMatch) {
    return `Failed to bind local proxy port ${portBindMatch[1]}.`;
  }

  const tunMatch = msg.match(/^Активен туннельный интерфейс \((.+)\)\. Режим hosts может перекрываться; используйте прокси-режим или исключите AIRoute в VPN\.$/);
  if (tunMatch) {
    return `Tunnel interface (${tunMatch[1]}) is active. Hosts mode may be overridden; use Proxy Shield or exclude AIRoute in VPN.`;
  }

  const envMatch = msg.match(/^Переменная ([^=]+)=(.+) может перехватывать трафик или конфликтовать с AIRoute\.$/);
  if (envMatch) {
    return `Variable ${envMatch[1]}=${envMatch[2]} may intercept traffic or conflict with AIRoute.`;
  }

  const hostsForeignMatch = msg.match(/^Вне секции AIRoute найдены записи для: (.+)\. Они могут перекрывать маршрутизацию\.$/);
  if (hostsForeignMatch) {
    return `Entries found outside AIRoute section for: ${hostsForeignMatch[1]}. They may override routing.`;
  }

  return msg;
}
