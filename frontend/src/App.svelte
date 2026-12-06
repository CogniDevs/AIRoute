<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import { fade, fly } from 'svelte/transition';
  import { lang, setLang, t, translateBackendMessage } from './lib/i18n';
  import {
    formatIPv4Input,
    formatIPv6Input,
    isValidGatewayAddress,
    isValidIPv4,
    isValidIPv6,
    clampPort,
    type IpMode
  } from './lib/ipMask';
  import {
    GetStatus,
    GetProviders,
    TestProvidersList,
    CancelProbe,
    ApplyAutoBest,
    ApplyRoutes,
    ClearRoutes,
    ToggleProxy,
    SetGatewayHost,
    GetGatewayHost,
    GetLocalProxyPort,
    SetLocalProxyPort,
    CheckCurrentStatus,
    SetUpstreamProxy,
    SetUpstreamProxies,
    SetUpstreamStrategy,
    GetUpstreamStrategy,
    GetProxyEvents,
    GetActiveTunnels,
    GetUpstreamProxies,
    ExportConfigJSON,
    ImportConfigJSON,
    NormalizeProxyURL,
    TestUpstreamProxy,
    CheckConflicts,
    ListAIApps,
    ConfigureAIAppProxy,
    LaunchAIApp,
    GetSystemProxyStatus,
    ConfigureSystemWideProxy,
    ToggleAppKillSwitch,
    AddCustomProvider,
    UpdateProvider,
    ToggleProvider,
    RemoveCustomProvider,
    ResetDefaultProviders,
    SyncCatalog,
    GetAutostart,
    SetAutostart
  } from '../wailsjs/go/main/App.js';
  import { EventsOn, EventsOff } from '../wailsjs/runtime/runtime.js';
  import { apps, diagnostics, domain, proxy } from '../wailsjs/go/models';
  import {
    AlertCircle,
    CheckCircle2,
    Activity,
    HelpCircle,
    RefreshCw,
    Shield,
    Server,
    X,
    ArrowUp,
    ArrowDown,
    Trash2,
    Plus,
    Copy,
    Power,
    Play,
    Square,
    ChevronRight,
    ChevronDown,
    Check
  } from 'lucide-svelte';
  import geminiSvg from './assets/images/services/gemini.svg?raw';
  import claudeSvg from './assets/images/services/claude.svg?raw';
  import chatgptSvg from './assets/images/services/chatgpt.svg?raw';
  import antigravitySvg from './assets/images/services/antigravity.svg?raw';
  import cursorSvg from './assets/images/services/cursor.svg?raw';
  import copilotSvg from './assets/images/services/copilot.svg?raw';
  import windsurfSvg from './assets/images/services/windsurf.svg?raw';
  import grokSvg from './assets/images/services/grok.svg?raw';

  const SERVICE_ICONS: Record<string, string> = {
    gemini: geminiSvg,
    claude: claudeSvg,
    chatgpt: chatgptSvg,
    antigravity: antigravitySvg,
    cursor: cursorSvg,
    copilot: copilotSvg,
    windsurf: windsurfSvg,
    grok: grokSvg
  };

  type Tab = 'routes' | 'settings';
  type RouteMode = 'hosts' | 'proxy';
  let activeTab: Tab = 'routes';
  let routeMode: RouteMode = 'hosts';
  let showServersModal = false;

  const STORAGE_TARGET_ENABLED = 'airoute_target_enabled';
  const STORAGE_SERVER_TEST_TARGETS = 'airoute_server_test_targets';

  const ALL_SERVICES = [
    { id: 'gemini', shortName: 'Gemini', name: 'Google Gemini', desc: 'Gemini Web, AI Studio, Generative Language API' },
    { id: 'claude', shortName: 'Claude', name: 'Anthropic Claude', desc: 'Claude AI, Anthropic API, Claude CDN' },
    { id: 'chatgpt', shortName: 'ChatGPT', name: 'OpenAI ChatGPT', desc: 'ChatGPT, OpenAI API, Sora, Auth0' },
    { id: 'antigravity', shortName: 'Antigravity', name: 'Antigravity IDE', desc: 'CloudCode PA, JetSki WebChannel, AICode' },
    { id: 'cursor', shortName: 'Cursor', name: 'Cursor IDE', desc: 'Cursor API, Repo42, Cloudflare Edge' },
    { id: 'copilot', shortName: 'Copilot', name: 'GitHub Copilot', desc: 'Copilot API, Proxy, Models GitHub AI' },
    { id: 'windsurf', shortName: 'Windsurf', name: 'Windsurf / Codeium', desc: 'Windsurf IDE, Codeium API, Inference' },
    { id: 'grok', shortName: 'Grok', name: 'xAI Grok', desc: 'Grok Web, xAI API' }
  ];

  interface ProbeProgress {
    done: number;
    total: number;
    current_id: string;
    current_name: string;
  }

  let status: domain.RouteState = new domain.RouteState({
    is_enabled: false,
    active_mode: 'hosts',
    active_target: 'all',
    active_provider: '',
    active_ip: '',
    latency_ms: 0,
    message: $t('status.initializing'),
    routes: {},
    patched_count: 0,
    total_count: ALL_SERVICES.length,
    hosts_path: '',
    proxy_running: false,
    proxy_addr: '',
    upstream_proxy: '',
    failed_targets: {}
  });

  let upstreamProxyInput = '';
  let upstreamStrategy = 'ha';
  let proxyEvents: proxy.ProxyEvent[] = [];
  let activeTunnels: proxy.ActiveTunnelInfo[] = [];
  let showProxyEvents = false;
  let showPoolModal = false;
  let showStrategyMenu = false;
  let poolDraftList: string[] = [];
  let poolNewProxy = '';
  let poolInputMode: 'line' | 'fields' = 'line';
  let poolHostMode: IpMode = 'v4';
  let poolFieldScheme = 'socks5h';
  let poolFieldHost = '';
  let poolFieldPort = '';
  let poolFieldUser = '';
  let poolFieldPass = '';
  let proxyPoolResults: Record<string, domain.ProbeResult[]> = {};
  let testingPoolItem = '';
  let gatewayIpMode: 'v4' | 'v6' = 'v4';
  $: isGatewayHostValid = isValidGatewayAddress(localProxyHost, gatewayIpMode);

  type ThemeMode = 'dark' | 'light' | 'system';
  const ACCENT_PRESETS = [
    { id: 'blue', primary: '#3b82f6', hover: '#60a5fa', glow: 'rgba(59, 130, 246, 0.25)' },
    { id: 'indigo', primary: '#6366f1', hover: '#818cf8', glow: 'rgba(99, 102, 241, 0.25)' },
    { id: 'emerald', primary: '#10b981', hover: '#34d399', glow: 'rgba(16, 185, 129, 0.25)' },
    { id: 'amber', primary: '#f59e0b', hover: '#fbbf24', glow: 'rgba(245, 158, 11, 0.25)' },
    { id: 'rose', primary: '#f43f5e', hover: '#fb7185', glow: 'rgba(244, 63, 94, 0.25)' }
  ];
  let themeMode: ThemeMode = (localStorage.getItem('airoute_theme') as ThemeMode) || 'dark';
  let accentId: string = localStorage.getItem('airoute_accent') || 'blue';
  let importFileEl: HTMLInputElement | null = null;

  function applyAppearance(mode: ThemeMode, accent: string) {
    const resolved =
      mode === 'system'
        ? (window.matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark')
        : mode;
    document.documentElement.setAttribute('data-theme', resolved);
    const preset = ACCENT_PRESETS.find((a) => a.id === accent) || ACCENT_PRESETS[0];
    document.documentElement.style.setProperty('--primary', preset.primary);
    document.documentElement.style.setProperty('--primary-hover', preset.hover);
    document.documentElement.style.setProperty('--primary-glow', preset.glow);
    document.documentElement.style.setProperty('--border-focus', preset.primary);
  }

  function setThemeMode(mode: ThemeMode) {
    themeMode = mode;
    localStorage.setItem('airoute_theme', mode);
    applyAppearance(themeMode, accentId);
  }

  function setAccentColor(id: string) {
    accentId = id;
    localStorage.setItem('airoute_accent', id);
    applyAppearance(themeMode, accentId);
  }
  $: upstreamPoolItems = upstreamProxyInput
    .split(/[,;\n\r]+/)
    .map((s) => s.trim())
    .filter(Boolean);
  let localProxyHost: string = '127.0.0.1';
  let localProxyPort: number = 18080;
  let showProxyFormatHelp = false;
  let proxyCardEl: HTMLElement | null = null;
  let isTestingProxy = false;
  let proxyProbeResults: domain.ProbeResult[] = [];
  let liveStatusResults: Record<string, domain.ProbeResult> = {};
  let isCheckingLiveStatus = false;
  let isProxyProbeCollapsed = false;
  let conflicts: diagnostics.ConflictReport | null = null;
  let isCheckingConflicts = false;
  let aiApps: apps.AppStatus[] = [];
  let systemProxyStatus: apps.SystemProxyStatus = { pacActive: false, terminalActive: false, pacUrl: '' };
  let isTogglingSystemProxy = false;
  let busyAppId: string = '';

  let providers: domain.Provider[] = [];
  let probeResults: domain.ProbeResult[] = [];
  let probingProviders = new Set<string>();
  let probeProgress: ProbeProgress = {
    done: 0,
    total: 0,
    current_id: '',
    current_name: ''
  };

  let isScanning: boolean = false;
  let isApplying: boolean = false;
  let isCancelling: boolean = false;
  let isSyncingCatalog: boolean = false;
  let autostartEnabled: boolean = false;
  let isTogglingAutostart: boolean = false;
  let errorMessage: string = '';
  let successNotice: string = '';
  let noticeTimer: ReturnType<typeof setTimeout> | null = null;

  // Filters
  let hideBrokenServers: boolean = true;
  let hideBrokenInSelectors: boolean = true;

  function loadTargetEnabled(): Record<string, boolean> {
    const defaults: Record<string, boolean> = {};
    for (const s of ALL_SERVICES) {
      defaults[s.id] = true;
    }
    try {
      if (typeof localStorage === 'undefined') return defaults;
      const raw = localStorage.getItem(STORAGE_TARGET_ENABLED);
      if (!raw) return defaults;
      const parsed = JSON.parse(raw);
      if (parsed && typeof parsed === 'object') {
        for (const s of ALL_SERVICES) {
          if (typeof parsed[s.id] === 'boolean') {
            defaults[s.id] = parsed[s.id];
          }
        }
      }
    } catch {
      // Ignore malformed localStorage
    }
    return defaults;
  }

  function saveTargetEnabled() {
    try {
      if (typeof localStorage !== 'undefined') {
        localStorage.setItem(STORAGE_TARGET_ENABLED, JSON.stringify(targetEnabled));
      }
    } catch {
      // Ignore storage errors
    }
  }

  function loadServerTestTargets(): string[] {
    const allIds = ALL_SERVICES.map(s => s.id);
    try {
      if (typeof localStorage === 'undefined') return allIds;
      const raw = localStorage.getItem(STORAGE_SERVER_TEST_TARGETS);
      if (!raw) return allIds;
      const parsed = JSON.parse(raw);
      if (Array.isArray(parsed)) {
        return allIds.filter(id => parsed.includes(id));
      }
      if (parsed && typeof parsed === 'object') {
        return allIds.filter(id => parsed[id] !== false);
      }
    } catch {
      // Ignore malformed localStorage
    }
    return allIds;
  }

  function saveServerTestTargets(targets: string[]) {
    try {
      if (typeof localStorage !== 'undefined') {
        localStorage.setItem(STORAGE_SERVER_TEST_TARGETS, JSON.stringify(targets));
      }
    } catch {
      // Ignore storage errors
    }
  }

  // Local selections per service
  let targetEnabled: Record<string, boolean> = loadTargetEnabled();
  let selectedServerTargets: string[] = loadServerTestTargets();

  let targetProvider: Record<string, string> = {
    gemini: 'auto',
    claude: 'auto',
    chatgpt: 'auto',
    antigravity: 'auto',
    cursor: 'auto',
    copilot: 'auto',
    windsurf: 'auto',
    grok: 'auto'
  };

  // Edit Server Modal state
  let isEditModalOpen: boolean = false;
  let editingProvider: domain.Provider | null = null;
  let editName: string = '';
  let editEndpoint: string = '';
  let editGateways: string = '';
  let editKind: string = 'doh';
  let editEnabled: boolean = true;

  // New Custom provider form
  let newName: string = '';
  let newEndpoint: string = '';
  let newIP: string = '';

  function showNotice(msg: string, ms: number = 4000) {
    if (noticeTimer) {
      clearTimeout(noticeTimer);
      noticeTimer = null;
    }
    successNotice = msg;
    if (msg) {
      noticeTimer = setTimeout(() => {
        successNotice = '';
        noticeTimer = null;
      }, ms);
    }
  }

  function mergeProbeResults(incoming: domain.ProbeResult[]) {
    if (!incoming || incoming.length === 0) return;
    const replacedKeys = new Set(incoming.map(r => `${r.provider_id}:${r.target}`));
    const kept = probeResults.filter(r => !replacedKeys.has(`${r.provider_id}:${r.target}`));
    probeResults = [...kept, ...incoming];
  }

  function syncTargetProvidersFromStatus(st: domain.RouteState) {
    if (!st || !st.routes) return;
    const next = { ...targetProvider };
    let changed = false;
    for (const s of ALL_SERVICES) {
      const r = st.routes[s.id];
      if (r && r.enabled && r.provider_id && r.provider_id !== 'auto') {
        if (next[s.id] !== r.provider_id) {
          next[s.id] = r.provider_id;
          changed = true;
        }
      }
    }
    if (changed) {
      targetProvider = next;
    }
  }

  function getServiceName(targetId: string): string {
    return ALL_SERVICES.find(s => s.id === targetId)?.name || targetId;
  }

  function isProviderInMainOptions(
    provId: string,
    srvId: string,
    provs: domain.Provider[],
    matrix: Record<string, domain.ProbeResult>,
    hideBroken: boolean
  ): boolean {
    if (!provId || provId === 'auto') return true;
    const prov = provs.find(p => p.id === provId);
    if (!prov || !prov.enabled) return false;
    const probe = matrix[`${prov.id}:${srvId}`];
    if (!probe || probe.is_clean) return true;
    return !hideBroken;
  }

  function getFallbackProviderLabel(
    provId: string,
    srvId: string,
    provs: domain.Provider[],
    st: domain.RouteState,
    matrix: Record<string, domain.ProbeResult>,
    currentLang: 'en' | 'ru' = $lang
  ): string {
    const prov = provs.find(p => p.id === provId);
    if (prov) {
      if (!prov.enabled) return $t('routes.providerDisabledOption', { name: prov.name });
      const probe = matrix[`${prov.id}:${srvId}`];
      if (probe && !probe.is_clean) {
        const reason = probe.reason ? translateBackendMessage(probe.reason, currentLang) : $t('common.unknownError');
        return $t('routes.unavailableReason', { name: prov.name, reason });
      }
      return prov.name;
    }
    const route = st?.routes?.[srvId];
    if (route && route.provider_id === provId && route.provider_name) {
      return route.provider_name;
    }
    return provId;
  }

  function toggleServerTestTarget(id: string) {
    const selected = new Set(selectedServerTargets);
    if (selected.has(id)) {
      selected.delete(id);
    } else {
      selected.add(id);
    }
    selectedServerTargets = ALL_SERVICES.map(s => s.id).filter(sid => selected.has(sid));
    saveServerTestTargets(selectedServerTargets);
  }

  function selectAllServerTestTargets() {
    selectedServerTargets = ALL_SERVICES.map(s => s.id);
    saveServerTestTargets(selectedServerTargets);
  }

  // Svelte 3 reactive computations
  $: activeServerServices = ALL_SERVICES.filter(s => selectedServerTargets.includes(s.id));

  $: progressPercent = probeProgress.total > 0
    ? Math.min(100, Math.round((probeProgress.done / probeProgress.total) * 100))
    : 0;

  $: probeMatrix = (() => {
    const map: Record<string, domain.ProbeResult> = {};
    for (const r of probeResults) {
      const key = `${r.provider_id}:${r.target}`;
      const existing = map[key];
      if (!existing) {
        map[key] = r;
      } else if (r.is_clean && (!existing.is_clean || r.latency_ms < existing.latency_ms)) {
        map[key] = r;
      }
    }
    return map;
  })();

  $: serverStats = (() => {
    const map: Record<string, {
      workingCount: number;
      workingServices: string[];
      avgLat: number;
      minLat: number;
      tested: boolean;
      clean: boolean;
      reason: string;
    }> = {};

    for (const p of providers) {
      let latSum = 0;
      let workingCount = 0;
      const workingServices: string[] = [];
      let minLat = 999999;
      let firstReason = '';
      let tested = false;

      for (const s of activeServerServices) {
        const r = probeMatrix[`${p.id}:${s.id}`];
        if (r) {
          tested = true;
          if (r.is_clean) {
            workingCount++;
            workingServices.push(s.name);
            latSum += r.latency_ms;
            if (r.latency_ms < minLat) minLat = r.latency_ms;
          } else if (!firstReason) {
            firstReason = r.reason;
          }
        }
      }

      const avgLat = workingCount > 0 ? Math.round(latSum / workingCount) : 0;
      map[p.id] = {
        workingCount,
        workingServices,
        avgLat,
        minLat: minLat === 999999 ? 0 : minLat,
        tested,
        clean: workingCount > 0,
        reason: firstReason
          ? translateBackendMessage(firstReason, $lang)
          : (workingCount > 0 ? $t('common.working') : $t('common.notTested'))
      };
    }
    return map;
  })();

  $: sortedProviders = [...providers].sort((a, b) => {
    const sa = serverStats[a.id] || { workingCount: 0, avgLat: 999999 };
    const sb = serverStats[b.id] || { workingCount: 0, avgLat: 999999 };
    if (sb.workingCount !== sa.workingCount) {
      return sb.workingCount - sa.workingCount;
    }
    if (sa.avgLat > 0 && sb.avgLat > 0) {
      return sa.avgLat - sb.avgLat;
    }
    if (sa.avgLat > 0) return -1;
    if (sb.avgLat > 0) return 1;
    return 0;
  });

  $: filteredProviders = hideBrokenServers
    ? sortedProviders.filter(p => {
        const st = serverStats[p.id];
        return !st || !st.tested || st.workingCount > 0;
      })
    : sortedProviders;

  $: hiddenServersCount = sortedProviders.length - filteredProviders.length;

  $: bestGlobalByService = (() => {
    const map: Record<string, domain.ProbeResult | undefined> = {};
    for (const s of ALL_SERVICES) {
      let best: domain.ProbeResult | undefined = undefined;
      for (const p of providers) {
        if (!p.enabled) continue;
        const r = probeMatrix[`${p.id}:${s.id}`];
        if (r && r.is_clean) {
          if (!best || r.latency_ms < best.latency_ms) {
            best = r;
          }
        }
      }
      map[s.id] = best;
    }
    return map;
  })();

  onMount(async () => {
    applyAppearance(themeMode, accentId);
    const mq = window.matchMedia('(prefers-color-scheme: light)');
    const onSystemTheme = () => {
      if (themeMode === 'system') applyAppearance('system', accentId);
    };
    mq.addEventListener('change', onSystemTheme);

    await Promise.all([refreshState(), loadProviders(), refreshConflicts(), refreshAIApps()]);

    EventsOn('proxy:status', (st: domain.RouteState) => {
      if (st) {
        status = st;
      }
      refreshAIApps();
    });

    EventsOn('diagnostics:changed', (rep: diagnostics.ConflictReport) => {
      if (rep) {
        conflicts = rep;
      }
    });

    try {
      upstreamStrategy = (await GetUpstreamStrategy()) || 'ha';
      localProxyHost = (await GetGatewayHost()) || '127.0.0.1';
      gatewayIpMode = localProxyHost.includes(':') ? 'v6' : 'v4';
      localProxyPort = (await GetLocalProxyPort()) || 18080;
    } catch {
      upstreamStrategy = 'ha';
    }
    void refreshLiveStatus();

    try {
      autostartEnabled = await GetAutostart();
    } catch {
      autostartEnabled = false;
    }

    EventsOn('probe:start', (ids: string[]) => {
      const list = Array.isArray(ids) ? ids : [];
      probingProviders = new Set(list);
      isScanning = true;
      isCancelling = false;
      probeProgress = {
        done: 0,
        total: list.length,
        current_id: '',
        current_name: ''
      };
    });

    EventsOn('probe:progress', (data: Partial<ProbeProgress>) => {
      if (!data) return;
      probeProgress = {
        done: typeof data.done === 'number' ? data.done : probeProgress.done,
        total: typeof data.total === 'number' ? data.total : probeProgress.total,
        current_id: data.current_id || '',
        current_name: data.current_name || ''
      };
    });

    EventsOn('probe:provider', (data: { provider_id: string; results: domain.ProbeResult[] }) => {
      if (!data) return;
      probingProviders.delete(data.provider_id);
      probingProviders = new Set(probingProviders);
      if (Array.isArray(data.results)) {
        mergeProbeResults(data.results);
      }
    });

    EventsOn('probe:cancelled', () => {
      probingProviders = new Set();
      isScanning = false;
      isCancelling = false;
      probeProgress = { done: 0, total: 0, current_id: '', current_name: '' };
    });

    EventsOn('probe:done', (data: { results?: domain.ProbeResult[]; cancelled?: boolean }) => {
      probingProviders = new Set();
      isScanning = false;
      isCancelling = false;
      probeProgress = { done: 0, total: 0, current_id: '', current_name: '' };
      if (data && Array.isArray(data.results)) {
        mergeProbeResults(data.results);
      }
      if (data && data.cancelled) {
        showNotice($t('notices.scanCancelled'), 3000);
      }
    });
  });

  onDestroy(() => {
    if (noticeTimer) {
      clearTimeout(noticeTimer);
      noticeTimer = null;
    }
    EventsOff('probe:start');
    EventsOff('probe:progress');
    EventsOff('probe:provider');
    EventsOff('probe:cancelled');
    EventsOff('probe:done');
    EventsOff('proxy:status');
    EventsOff('diagnostics:changed');
  });

  async function refreshProxyEvents() {
    try {
      const [evs, tunnels] = await Promise.all([GetProxyEvents(30), GetActiveTunnels()]);
      proxyEvents = evs || [];
      activeTunnels = tunnels || [];
    } catch {
      proxyEvents = [];
      activeTunnels = [];
    }
  }

  async function handleExportConfig() {
    try {
      const jsonStr = await ExportConfigJSON();
      const blob = new Blob([jsonStr], { type: 'application/json' });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = 'airoute-config.json';
      a.click();
      URL.revokeObjectURL(url);
      showNotice($t('settings.exportDone'), 3000);
    } catch (err: any) {
      errorMessage = String(err);
    }
  }

  async function handleImportConfigFile(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const file = input.files?.[0];
    input.value = '';
    if (!file) return;
    try {
      const text = await file.text();
      status = await ImportConfigJSON(text);
      upstreamStrategy = (await GetUpstreamStrategy()) || 'ha';
      const pool = await GetUpstreamProxies();
      upstreamProxyInput = (pool && pool.length > 0) ? pool.join(', ') : (status.upstream_proxy || '');
      await loadProviders();
      showNotice($t('settings.importDone'), 3000);
    } catch (err: any) {
      errorMessage = String(err);
    }
  }

  function shortProbeError(reason?: string): string {
    const r = (reason || '').toLowerCase();
    if (r.includes('region') || r.includes('geo') || r.includes('location')) return 'GEO';
    if (r.includes('429') || r.includes('rate') || r.includes('unusual')) return '429';
    if (r.includes('captcha') || r.includes('challenge') || r.includes('bot')) return 'BOT';
    if (r.includes('timeout')) return 'TMO';
    if (r.includes('passthrough')) return 'DIR';
    return '×';
  }

  function localizeProbeReason(reason: string | undefined, currentLang: string): string {
    const raw = (reason || '').trim();
    const r = raw.toLowerCase();
    if (currentLang === 'ru') {
      if (r.includes('region') || r.includes('geo') || r.includes('location')) return 'Регион не поддерживается (геоблок)';
      if (r.includes('429') || r.includes('rate') || r.includes('unusual')) return 'Лимит запросов / подозрительная активность (429)';
      if (r.includes('captcha') || r.includes('challenge') || r.includes('bot')) return 'Блокировка анти-ботом / капча';
      if (r.includes('timeout')) return 'Превышен таймаут соединения';
      if (r.includes('passthrough')) return 'Провайдер не подменяет домен (passthrough)';
      if (r.includes('tls')) return 'Ошибка проверки TLS-сертификата';
      if (r.includes('stub')) return 'Заглушка провайдера (не проксирует)';
      return raw ? translateBackendMessage(raw, 'ru') : 'Неизвестная ошибка';
    }
    if (r.includes('region') || r.includes('geo') || r.includes('location')) return 'Region not supported (Geo-blocked)';
    if (r.includes('429') || r.includes('rate') || r.includes('unusual')) return 'Rate limited / Unusual traffic (429)';
    if (r.includes('captcha') || r.includes('challenge') || r.includes('bot')) return 'Blocked by Anti-Bot / Captcha';
    if (r.includes('timeout')) return 'Connection timeout';
    if (r.includes('passthrough')) return 'Provider does not substitute this domain (passthrough)';
    return raw ? translateBackendMessage(raw, 'en') : 'Unknown error';
  }

  function formatBadgeTooltip(serviceName: string, res: domain.ProbeResult | undefined, pending: boolean, currentLang: string): string {
    if (pending) {
      return `${serviceName}: ${$t('servers.probingEllipsis')}`;
    }
    if (!res) {
      return `${serviceName}: ${$t('common.notTested')}`;
    }
    if (res.is_clean) {
      return currentLang === 'ru'
        ? `${serviceName}: Доступен (${res.latency_ms} мс)`
        : `${serviceName}: Available (${res.latency_ms} ms)`;
    }
    return `${serviceName}: ${localizeProbeReason(res.reason, currentLang)}`;
  }

  function handleHostInput(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    if (gatewayIpMode === 'v4') {
      localProxyHost = formatIPv4Input(input.value, localProxyHost);
    } else {
      localProxyHost = formatIPv6Input(input.value, localProxyHost);
    }
    input.value = localProxyHost;
  }

  function toggleGatewayIpMode() {
    gatewayIpMode = gatewayIpMode === 'v4' ? 'v6' : 'v4';
    localProxyHost = gatewayIpMode === 'v4' ? '127.0.0.1' : '::1';
  }

  function handlePoolHostInput(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const raw = input.value.trim();
    // Smart paste: support ip:port:user:pass or ip:port directly into host field
    if (raw.includes(':') && poolHostMode !== 'v6') {
      const parts = raw.split(':');
      if (parts.length === 4 && isValidIPv4(parts[0])) {
        poolFieldHost = parts[0];
        poolFieldPort = clampPort(parts[1]);
        poolFieldUser = parts[2];
        poolFieldPass = parts[3];
        input.value = poolFieldHost;
        return;
      }
      if (parts.length === 2 && parts[0] && /^\d{1,5}$/.test(parts[1])) {
        poolFieldHost = poolHostMode === 'v4' ? formatIPv4Input(parts[0], poolFieldHost) : parts[0];
        poolFieldPort = clampPort(parts[1]);
        input.value = poolFieldHost;
        return;
      }
    }

    if (poolHostMode === 'v4') {
      poolFieldHost = formatIPv4Input(input.value, poolFieldHost);
    } else if (poolHostMode === 'v6') {
      poolFieldHost = formatIPv6Input(input.value, poolFieldHost);
    } else {
      poolFieldHost = input.value.replace(/\s+/g, '');
    }
    input.value = poolFieldHost;
  }

  function handlePoolPortInput(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    poolFieldPort = clampPort(input.value);
    input.value = poolFieldPort;
  }

  async function selectPoolStrategy(next: string) {
    showStrategyMenu = false;
    try {
      await SetUpstreamStrategy(next);
      upstreamStrategy = next;
      await refreshProxyEvents();
    } catch (err: any) {
      errorMessage = String(err);
    }
  }

  function openPoolModal() {
    poolDraftList = [...upstreamPoolItems];
    poolNewProxy = '';
    showPoolModal = true;
  }

  async function addPoolProxy() {
    let raw = '';
    if (poolInputMode === 'fields') {
      const h = poolFieldHost.trim();
      const p = String(poolFieldPort).trim();
      if (!h || !p) {
        errorMessage = 'Укажите адрес и порт прокси';
        return;
      }
      if (poolHostMode === 'v4' && !isValidIPv4(h)) {
        errorMessage = 'Некорректный IPv4-адрес прокси';
        return;
      }
      if (poolHostMode === 'v6' && !isValidIPv6(h)) {
        errorMessage = 'Некорректный IPv6-адрес прокси';
        return;
      }
      const u = poolFieldUser.trim();
      const pw = poolFieldPass.trim();
      const auth = u ? (pw ? `${encodeURIComponent(u)}:${encodeURIComponent(pw)}@` : `${encodeURIComponent(u)}@`) : '';
      const hostPart = h.includes(':') && !h.startsWith('[') ? `[${h}]` : h;
      raw = `${poolFieldScheme}://${auth}${hostPart}:${p}`;
    } else {
      raw = poolNewProxy.trim();
    }
    if (!raw) return;

    try {
      const normalized = await NormalizeProxyURL(raw, poolFieldScheme || 'socks5h');
      if (!normalized) return;
      if (!poolDraftList.includes(normalized)) {
        poolDraftList = [...poolDraftList, normalized];
      }
      poolNewProxy = '';
      poolFieldHost = '';
      poolFieldPort = '';
      poolFieldUser = '';
      poolFieldPass = '';
      errorMessage = '';
    } catch (err: any) {
      errorMessage = String(err);
    }
  }

  function movePoolProxy(idx: number, dir: -1 | 1) {
    const target = idx + dir;
    if (target < 0 || target >= poolDraftList.length) return;
    const copy = [...poolDraftList];
    [copy[idx], copy[target]] = [copy[target], copy[idx]];
    poolDraftList = copy;
  }

  function removePoolProxy(idx: number) {
    poolDraftList = poolDraftList.filter((_, i) => i !== idx);
  }

  async function testPoolProxy(item: string) {
    if (!item || testingPoolItem) return;
    testingPoolItem = item;
    errorMessage = '';
    try {
      const enabled = getEnabledTargets();
      const res = await TestUpstreamProxy(item, enabled);
      proxyPoolResults = { ...proxyPoolResults, [item]: res || [] };
    } catch (err: any) {
      errorMessage = String(err);
    } finally {
      testingPoolItem = '';
    }
  }

  async function savePoolModal() {
    try {
      status = await SetUpstreamProxies(poolDraftList);
      await SetUpstreamStrategy(upstreamStrategy);
      upstreamProxyInput = poolDraftList.join(', ');
      showPoolModal = false;
      await refreshProxyEvents();
    } catch (err: any) {
      errorMessage = String(err);
    }
  }

  async function refreshState() {
    try {
      status = await GetStatus();
      upstreamProxyInput = status.upstream_proxy || '';
      if (status.proxy_addr) {
        const m = status.proxy_addr.match(/:(\d+)$/);
        if (m) {
          const p = Number(m[1]);
          if (p >= 1 && p <= 65535) localProxyPort = p;
        }
      }
      syncTargetProvidersFromStatus(status);
    } catch (err: any) {
      errorMessage = String(err);
    }
  }

  async function loadProviders() {
    try {
      providers = await GetProviders();
    } catch (err: any) {
      errorMessage = String(err);
    }
  }

  async function handleToggleAutostart() {
    if (isTogglingAutostart) return;
    isTogglingAutostart = true;
    errorMessage = '';
    const next = !autostartEnabled;
    try {
      await SetAutostart(next);
      autostartEnabled = next;
      showNotice(next ? $t('notices.autostartEnabled') : $t('notices.autostartDisabled'), 3000);
    } catch (err: any) {
      errorMessage = String(err);
    } finally {
      isTogglingAutostart = false;
    }
  }

  function getEnabledTargets(): string[] {
    return ALL_SERVICES.filter(s => targetEnabled[s.id]).map(s => s.id);
  }

  function reportApplyOutcome(st: domain.RouteState, defaultSuccessMsg: string) {
    if (st.message === 'Подбор отменён') {
      showNotice($t('notices.selectionCancelled'), 3000);
      return;
    }
    const failedKeys = Object.keys(st.failed_targets || {});
    if (failedKeys.length > 0) {
      const failedNames = failedKeys.map(id => getServiceName(id)).join(', ');
      if (st.patched_count === 0) {
        errorMessage = $t('notices.noSuitableDnsFor', { names: failedNames });
      } else {
        showNotice($t('notices.routesUpdatedPartial', { count: st.patched_count, failedNames }), 5000);
      }
      return;
    }
    showNotice(defaultSuccessMsg, 4000);
  }

  async function handleCancelProbe() {
    if (isCancelling) return;
    isCancelling = true;
    try {
      await CancelProbe();
    } catch (err: any) {
      errorMessage = String(err);
      isCancelling = false;
    }
  }

  async function handleAutoBest() {
    isApplying = true;
    errorMessage = '';
    showNotice('');
    try {
      const enabled = getEnabledTargets();
      if (enabled.length === 0) {
        errorMessage = $t('notices.enableOneService');
        return;
      }
      status = await ApplyAutoBest(enabled);
      syncTargetProvidersFromStatus(status);
      reportApplyOutcome(status, $t('notices.autoBestApplied'));
    } catch (err: any) {
      errorMessage = String(err);
    } finally {
      isApplying = false;
      isCancelling = false;
    }
  }

  async function handleApplyManual() {
    isApplying = true;
    errorMessage = '';
    showNotice('');
    try {
      const enabled = getEnabledTargets();
      status = await ApplyRoutes(targetProvider, enabled);
      syncTargetProvidersFromStatus(status);
      reportApplyOutcome(status, $t('notices.routesUpdated'));
    } catch (err: any) {
      errorMessage = String(err);
    } finally {
      isApplying = false;
      isCancelling = false;
    }
  }

  async function handleClearHosts() {
    isApplying = true;
    errorMessage = '';
    showNotice('');
    try {
      status = await ClearRoutes();
      showNotice($t('notices.hostsCleared'), 4000);
    } catch (err: any) {
      errorMessage = String(err);
    } finally {
      isApplying = false;
    }
  }

  async function handleTestAll() {
    if (selectedServerTargets.length === 0) {
      errorMessage = $t('notices.selectOneServiceForPing');
      return;
    }
    isScanning = true;
    isCancelling = false;
    errorMessage = '';
    showNotice('');
    try {
      const res = await TestProvidersList(selectedServerTargets);
      if (Array.isArray(res) && res.length > 0) {
        mergeProbeResults(res);
      }
    } catch (err: any) {
      errorMessage = String(err);
    } finally {
      isScanning = false;
      isCancelling = false;
      probeProgress = { done: 0, total: 0, current_id: '', current_name: '' };
    }
  }

  async function handleApplyProviderToAll(provId: string) {
    isApplying = true;
    errorMessage = '';
    showNotice('');
    try {
      const enabled = getEnabledTargets();
      if (enabled.length === 0) {
        errorMessage = $t('notices.enableOneServiceOnSmartHosts');
        return;
      }
      const nextSelections = { ...targetProvider };
      for (const id of enabled) {
        nextSelections[id] = provId;
      }
      targetProvider = nextSelections;

      status = await ApplyRoutes(nextSelections, enabled);
      syncTargetProvidersFromStatus(status);

      const provName = providers.find(p => p.id === provId)?.name || provId;
      if (status.message === 'Подбор отменён') {
        showNotice($t('notices.applyCancelled'), 3000);
        return;
      }
      const failedKeys = Object.keys(status.failed_targets || {});
      if (failedKeys.length > 0) {
        const failedNames = failedKeys.map(id => getServiceName(id)).join(', ');
        if (failedKeys.length >= enabled.length) {
          errorMessage = $t('notices.providerNoSuitableDns', { provName });
        } else {
          showNotice($t('notices.providerAppliedPartial', { provName, count: status.patched_count, failedNames }), 5000);
        }
      } else {
        showNotice($t('notices.providerAppliedAll', { provName }), 4000);
      }
    } catch (err: any) {
      errorMessage = String(err);
    } finally {
      isApplying = false;
      isCancelling = false;
    }
  }

  function copyProxyEnv() {
    const addr = status.proxy_addr || `127.0.0.1:${localProxyPort || 18080}`;
    navigator.clipboard.writeText(`http://${addr}`);
    showNotice($t('notices.proxyAddrCopied', { addr }), 3000);
  }

  function handleWindowClick(e: MouseEvent) {
    showStrategyMenu = false;
    if (!showProxyFormatHelp) return;
    const target = e.target as Node | null;
    if (proxyCardEl && target && !proxyCardEl.contains(target)) {
      showProxyFormatHelp = false;
    }
  }

  async function refreshConflicts() {
    isCheckingConflicts = true;
    try {
      conflicts = await CheckConflicts();
    } catch (err: any) {
      errorMessage = String(err);
    } finally {
      isCheckingConflicts = false;
    }
  }

  async function refreshAIApps() {
    try {
      const [appsList, sysStatus] = await Promise.all([ListAIApps(), GetSystemProxyStatus()]);
      aiApps = appsList;
      systemProxyStatus = sysStatus;
    } catch (err: any) {
      errorMessage = String(err);
    }
  }

  async function ensureProxyGatewayRunning(): Promise<boolean> {
    if (status.proxy_running) return true;
    const port = Number(localProxyPort);
    if (!Number.isInteger(port) || port < 1 || port > 65535) {
      errorMessage = $t('notices.invalidProxyPort');
      return false;
    }
    status = await SetUpstreamProxy(upstreamProxyInput.trim());
    upstreamProxyInput = status.upstream_proxy || '';
    status = await ToggleProxy(true, port);
    return status.proxy_running;
  }

  async function handleTestUpstreamProxy() {
    isTestingProxy = true;
    errorMessage = '';
    try {
      const target = upstreamPoolItems[0] || status.upstream_proxy || '';
      const enabled = getEnabledTargets();
      proxyProbeResults = await TestUpstreamProxy(target, enabled);
      isProxyProbeCollapsed = false;
      showNotice($t('notices.proxyProbeDone'), 3000);
    } catch (err: any) {
      errorMessage = String(err);
    } finally {
      isTestingProxy = false;
    }
  }

  async function refreshLiveStatus() {
    if (isCheckingLiveStatus) return;
    isCheckingLiveStatus = true;
    try {
      const res = await CheckCurrentStatus(ALL_SERVICES.map((s) => s.id));
      const next: Record<string, domain.ProbeResult> = {};
      const nextMatrix = { ...probeMatrix };
      let routesUpdated = false;
      let matrixUpdated = false;

      for (const r of res || []) {
        next[r.target] = r;

        // When probing via active hosts routes, sync fresh latency & health back into the route cards and provider matrix.
        if (!status.proxy_running && r.provider_id && r.provider_id !== 'system') {
          const activeRoute = status.routes?.[r.target];
          if (activeRoute && activeRoute.enabled) {
            if (r.is_clean && r.latency_ms > 0) {
              activeRoute.latency_ms = r.latency_ms;
              activeRoute.error = '';
              routesUpdated = true;
            } else if (!r.is_clean && r.reason) {
              activeRoute.error = r.reason;
              routesUpdated = true;
            }
          }

          if (r.provider_id !== 'auto') {
            nextMatrix[`${r.provider_id}:${r.target}`] = r;
            matrixUpdated = true;
          }
        }
      }

      liveStatusResults = next;
      if (matrixUpdated) {
        probeMatrix = nextMatrix;
      }
      if (routesUpdated) {
        status = { ...status, routes: { ...status.routes } } as domain.RouteState;
      }
    } catch {
      // Ignore transient probe errors on background status refresh.
    } finally {
      isCheckingLiveStatus = false;
    }
  }

  async function handleToggleAppProxy(appItem: apps.AppStatus) {
    busyAppId = appItem.id;
    errorMessage = '';
    try {
      const enable = !appItem.proxyEnabled;
      if (enable) {
        const ok = await ensureProxyGatewayRunning();
        if (!ok) return;
      }
      aiApps = await ConfigureAIAppProxy(appItem.id, enable);
      if (
        !enable &&
        status.proxy_running &&
        !systemProxyStatus.pacActive &&
        !systemProxyStatus.terminalActive &&
        !aiApps.some((item) => item.installed && item.proxyEnabled)
      ) {
        const port = Number(localProxyPort) || 18080;
        status = await ToggleProxy(false, port);
      }
      showNotice(
        enable
          ? $t('notices.appProxyEnabled', { name: appItem.name })
          : $t('notices.appProxyDisabled', { name: appItem.name }),
        3000
      );
    } catch (err: any) {
      errorMessage = String(err);
    } finally {
      busyAppId = '';
    }
  }

  async function handleToggleSystemWideProxy() {
    isTogglingSystemProxy = true;
    errorMessage = '';
    try {
      const enable = !(systemProxyStatus.pacActive || systemProxyStatus.terminalActive);
      const port = Number(localProxyPort) || 18080;
      if (enable) {
        status = await SetUpstreamProxy(upstreamProxyInput.trim());
        upstreamProxyInput = status.upstream_proxy || '';
      }
      systemProxyStatus = await ConfigureSystemWideProxy(enable, port);
      await Promise.all([refreshState(), refreshAIApps()]);
      showNotice(enable ? $t('notices.systemProxyEnabled') : $t('notices.systemProxyDisabled'), 3000);
    } catch (err: any) {
      errorMessage = String(err);
    } finally {
      isTogglingSystemProxy = false;
    }
  }

  async function handleLaunchApp(appItem: apps.AppStatus) {
    busyAppId = appItem.id;
    errorMessage = '';
    try {
      const ok = await ensureProxyGatewayRunning();
      if (!ok) return;
      aiApps = await LaunchAIApp(appItem.id);
      showNotice($t('notices.appLaunched', { name: appItem.name }), 3000);
    } catch (err: any) {
      errorMessage = String(err);
    } finally {
      busyAppId = '';
    }
  }

  async function handleToggleAppKillSwitch(appItem: apps.AppStatus) {
    busyAppId = appItem.id;
    errorMessage = '';
    try {
      aiApps = await ToggleAppKillSwitch(appItem.id, !appItem.killSwitchActive);
      showNotice(
        !appItem.killSwitchActive
          ? $t('notices.appKillSwitchEnabled', { name: appItem.name })
          : $t('notices.appKillSwitchDisabled', { name: appItem.name }),
        3000
      );
    } catch (err: any) {
      errorMessage = String(err);
    } finally {
      busyAppId = '';
    }
  }

  // Provider Editing
  function openEditModal(prov: domain.Provider) {
    editingProvider = prov;
    editName = prov.name;
    editEndpoint = prov.endpoint;
    editGateways = (prov.gateways || []).join(', ');
    editKind = prov.kind || 'doh';
    editEnabled = prov.enabled;
    isEditModalOpen = true;
  }

  function closeEditModal() {
    isEditModalOpen = false;
    editingProvider = null;
  }

  async function handleSaveEditedProvider() {
    if (!editingProvider || !editName.trim() || !editEndpoint.trim()) {
      errorMessage = $t('notices.enterNameAndEndpointEdit');
      return;
    }
    try {
      const gws = editGateways.split(',').map(s => s.trim()).filter(Boolean);
      const updated = new domain.Provider({
        id: editingProvider.id,
        name: editName.trim(),
        kind: editKind,
        endpoint: editEndpoint.trim(),
        fallback_ips: editingProvider.fallback_ips || [],
        gateways: gws,
        enabled: editEnabled,
        is_custom: editingProvider.is_custom
      });

      await UpdateProvider(updated);
      await loadProviders();
      closeEditModal();
      showNotice($t('notices.serverSaved', { name: updated.name }), 3000);
    } catch (err: any) {
      errorMessage = String(err);
    }
  }

  async function handleToggleProvider(id: string, current: boolean) {
    try {
      await ToggleProvider(id, !current);
      await loadProviders();
    } catch (err: any) {
      errorMessage = String(err);
    }
  }

  async function handleResetProviders() {
    if (!confirm($t('notices.confirmResetProviders'))) return;
    try {
      await ResetDefaultProviders();
      await loadProviders();
      showNotice($t('notices.providersReset'), 3000);
    } catch (err: any) {
      errorMessage = String(err);
    }
  }

  async function handleSyncCatalog() {
    isSyncingCatalog = true;
    errorMessage = '';
    showNotice('');
    try {
      const count = await SyncCatalog();
      await loadProviders();
      showNotice($t('notices.catalogSynced', { count }), 4000);
    } catch (err: any) {
      errorMessage = String(err);
    } finally {
      isSyncingCatalog = false;
    }
  }

  function copyProviderEndpoint(prov: domain.Provider) {
    const textToCopy = prov.endpoint || (prov.gateways && prov.gateways[0]) || '';
    if (textToCopy) {
      navigator.clipboard.writeText(textToCopy);
      showNotice($t('notices.endpointCopied', { text: textToCopy }), 3000);
    }
  }

  async function handleAddCustom() {
    if (!newName.trim() || !newEndpoint.trim()) {
      errorMessage = $t('notices.enterNameAndEndpointAdd');
      return;
    }
    try {
      const ep = newEndpoint.trim();
      const p = new domain.Provider({
        id: 'custom-' + Date.now(),
        name: newName.trim(),
        kind: ep.startsWith('http') ? 'doh' : 'udp',
        endpoint: ep,
        fallback_ips: newIP.trim() ? [newIP.trim()] : [],
        gateways: newIP.trim() ? [newIP.trim()] : [],
        enabled: true,
        is_custom: true
      });
      await AddCustomProvider(p);
      newName = '';
      newEndpoint = '';
      newIP = '';
      await loadProviders();
      showServersModal = true;
      showNotice($t('notices.serverAdded', { name: p.name }), 3000);
    } catch (err: any) {
      errorMessage = String(err);
    }
  }

  async function handleRemove(id: string) {
    try {
      await RemoveCustomProvider(id);
      probeResults = probeResults.filter(r => r.provider_id !== id);
      await loadProviders();
      showNotice($t('notices.serverRemoved'), 3000);
    } catch (err: any) {
      errorMessage = String(err);
    }
  }
</script>

<svelte:window on:click={handleWindowClick} />

<div class="app-layout">
  <!-- Minimalist Header -->
  <header class="navbar">
    <nav class="nav-links">
      <button class="nav-item" class:active={activeTab === 'routes'} on:click={() => activeTab = 'routes'}>
        <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2">
          <polyline points="22 12 18 12 15 21 9 3 6 12 2 12"></polyline>
        </svg>
        <span>{$t('nav.routing')}</span>
        {#if conflicts?.hasConflicts}
          <span class="count-pill warn-pill">{conflicts.items.length}</span>
        {/if}
      </button>

      <button class="nav-item" class:active={activeTab === 'settings'} on:click={() => activeTab = 'settings'}>
        <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2">
          <circle cx="12" cy="12" r="3"></circle>
          <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 0 1 0 2.83 2 2 0 0 1-2.83 0l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-2 2 2 2 0 0 1-2-2v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 0 1-2.83 0 2 2 0 0 1 0-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1-2-2 2 2 0 0 1 2-2h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 0 1 0-2.83 2 2 0 0 1 2.83 0l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 2-2 2 2 0 0 1 2 2v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 0 1 2.83 0 2 2 0 0 1 0 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 2 2 2 2 0 0 1-2 2h-.09a1.65 1.65 0 0 0-1.51 1z"></path>
        </svg>
        <span>{$t('nav.settings')}</span>
      </button>
    </nav>

    <div class="lang-switcher" role="group" aria-label={$t('nav.langLabel')}>
      <button
        type="button"
        class="lang-btn"
        class:active={$lang === 'en'}
        on:click={() => setLang('en')}
      >EN</button>
      <button
        type="button"
        class="lang-btn"
        class:active={$lang === 'ru'}
        on:click={() => setLang('ru')}
      >RU</button>
    </div>
  </header>

  <!-- Notifications -->
  {#if errorMessage}
    <div class="notification-bar error">
      <AlertCircle size={16} />
      <span>{translateBackendMessage(errorMessage, $lang)}</span>
      <button class="icon-close" on:click={() => errorMessage = ''} aria-label={$t('common.close')}>
        <X size={14} />
      </button>
    </div>
  {/if}

  {#if successNotice}
    <div class="notification-bar success">
      <CheckCircle2 size={16} />
      <span>{successNotice}</span>
      <button class="icon-close" on:click={() => showNotice('')} aria-label={$t('common.close')}>
        <X size={14} />
      </button>
    </div>
  {/if}

  <!-- Main Content -->
  <main class="view-body">
    <!-- 1. ROUTING TAB (Smart Hosts + Proxy Shield mode switcher) -->
    {#if activeTab === 'routes'}
      <div class="mode-switcher" role="tablist" aria-label={$t('nav.routing')}>
        <div class="mode-thumb" class:is-proxy={routeMode === 'proxy'}></div>
        <button
          type="button"
          role="tab"
          aria-selected={routeMode === 'hosts'}
          class="mode-btn"
          class:active={routeMode === 'hosts'}
          on:click={() => routeMode = 'hosts'}
        >
          <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2">
            <polyline points="22 12 18 12 15 21 9 3 6 12 2 12"></polyline>
          </svg>
          <span class="mode-title">{$t('nav.smartHosts')}</span>
        </button>
        <button
          type="button"
          role="tab"
          aria-selected={routeMode === 'proxy'}
          class="mode-btn"
          class:active={routeMode === 'proxy'}
          on:click={() => routeMode = 'proxy'}
        >
          <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2">
            <path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"></path>
          </svg>
          <span class="mode-title">{$t('nav.proxyShield')}</span>
          {#if status.proxy_running}
            <span class="status-indicator active"></span>
          {/if}
        </button>
      </div>

      {#if routeMode === 'hosts'}
      <div class="routes-view">
        <!-- Hosts Status Hero Card -->
        <div class="status-hero">
          <div class="hero-left">
            <div class="hero-title-row">
              <span class="status-indicator" class:active={status.patched_count > 0}></span>
              <span class="hero-title">
                {#if status.patched_count > 0}
                  {$t('routes.patchedSummary', { patched: status.patched_count, total: status.total_count })}
                {:else}
                  {$t('routes.notApplied')}
                {/if}
              </span>
            </div>
            {#if isScanning || isApplying}
              <div class="hero-subline hero-progress-text" title={probeProgress.current_name || ''}>
                {#if probeProgress.total > 0}
                  {probeProgress.current_name
                    ? $t('routes.probingProgressNamed', { done: probeProgress.done, total: probeProgress.total, name: probeProgress.current_name })
                    : $t('routes.probingProgress', { done: probeProgress.done, total: probeProgress.total })}
                {:else}
                  {$t('routes.selectingAndApplying')}
                {/if}
              </div>
            {:else}
              <div class="hero-subline hero-path" title={status.hosts_path}>
                <span>hosts:</span> {status.hosts_path || $t('routes.detectingPath')}
              </div>
            {/if}
          </div>

          <div class="hero-actions">
            <button class="btn-action primary" disabled={isApplying || isScanning} on:click={handleAutoBest}>
              {#if isApplying}
                <span class="mini-spinner"></span>
                <span>{$t('common.applying')}</span>
              {:else}
                <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2">
                  <polygon points="13 2 3 14 12 14 11 22 21 10 12 10 13 2"></polygon>
                </svg>
                <span>{$t('routes.autoBestApply')}</span>
              {/if}
            </button>

            <button class="btn-action secondary" disabled={isApplying || isScanning} on:click={handleApplyManual}>
              <span>{$t('common.apply')}</span>
            </button>

            {#if isScanning || isApplying}
              <button class="btn-action danger" disabled={isCancelling} on:click={handleCancelProbe}>
                <span>{isCancelling ? $t('common.cancelling') : $t('common.cancel')}</span>
              </button>
            {/if}

            {#if status.patched_count > 0}
              <button class="btn-action danger" disabled={isApplying || isScanning} on:click={handleClearHosts}>
                <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2">
                  <polyline points="3 6 5 6 21 6"></polyline>
                  <path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6m3 0V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"></path>
                </svg>
                <span>{$t('routes.rollbackHosts')}</span>
              </button>
            {/if}
          </div>

          {#if isScanning || isApplying}
            <div class="hero-progress-track" aria-hidden="true">
              <div
                class="hero-progress-fill"
                class:indeterminate={probeProgress.total === 0}
                style={probeProgress.total > 0 ? `width: ${progressPercent}%` : ''}
              ></div>
            </div>
          {/if}
        </div>

        <div class="hosts-hint-banner">
          <div class="hosts-hint-text">
            <strong>Smart Hosts</strong> {$t('routes.hintPrefix')} <code>hosts</code> {$t('routes.hintMiddle')} <code>hosts</code> —
            <button class="link-inline" on:click={() => routeMode = 'proxy'}>{$t('routes.hintLink')}</button>.
          </div>
          {#if conflicts?.vpnActive}
            <span class="badge badge-warn">{$t('routes.vpnActiveBadge')}</span>
          {/if}
        </div>

        <!-- Filter toggle for selectors -->
        <div class="routes-filter-row">
          <label class="toggle-label">
            <input type="checkbox" bind:checked={hideBrokenInSelectors} />
            <span>{$t('routes.hideBrokenInSelectors')}</span>
          </label>
          <button type="button" class="btn-secondary btn-sm icon-pill-btn" on:click={() => showServersModal = true} title={$t('nav.dnsGateways')}>
            <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2">
              <rect x="2" y="3" width="20" height="7" rx="2"></rect>
              <rect x="2" y="14" width="20" height="7" rx="2"></rect>
              <line x1="6" y1="6.5" x2="6.01" y2="6.5"></line>
              <line x1="6" y1="17.5" x2="6.01" y2="17.5"></line>
            </svg>
            <span>{$t('nav.dnsGateways')} ({providers.length})</span>
          </button>
        </div>

        <!-- Service Cards Grid -->
        <div class="service-list">
          {#each ALL_SERVICES as srv}
            <div class="service-card" class:disabled={!targetEnabled[srv.id]}>
              <div class="service-lead">
                <label class="custom-checkbox">
                  <input type="checkbox" bind:checked={targetEnabled[srv.id]} on:change={saveTargetEnabled} />
                  <span class="checkmark"></span>
                </label>

                <div class="service-icon-box" aria-hidden="true">
                  {@html SERVICE_ICONS[srv.id] || ''}
                  <span
                    class="service-status-dot"
                    class:ok={status.routes?.[srv.id]?.enabled && status.routes?.[srv.id]?.ip && !status.routes?.[srv.id]?.error}
                    class:err={Boolean(status.failed_targets?.[srv.id] || status.routes?.[srv.id]?.error)}
                  ></span>
                </div>

                <div class="service-info">
                  <div class="service-name-row">
                    <span class="service-name">{srv.name}</span>
                    {#if status.routes && status.routes[srv.id] && status.routes[srv.id].enabled}
                      <span class="badge-active">{$t('routes.hostsActiveBadge')}</span>
                    {/if}
                  </div>
                  <span class="service-domains">{srv.desc}</span>

                  <!-- Current Applied Info -->
                  <div class="current-route-info">
                    {#if status.routes && status.routes[srv.id] && status.routes[srv.id].enabled && status.routes[srv.id].ip}
                      <span class="route-ip">{status.routes[srv.id].ip}</span>
                      <span class="sep">|</span>
                      <span class="route-prov">{status.routes[srv.id].provider_name || 'Smart DNS'}</span>
                      {#if status.routes[srv.id].error}
                        <span class="sep">|</span>
                        <span class="route-error-badge">{localizeProbeReason(status.routes[srv.id].error, $lang)}</span>
                      {:else if status.routes[srv.id].latency_ms > 0}
                        <span class="sep">|</span>
                        <span class="route-lat">{status.routes[srv.id].latency_ms} ms</span>
                      {/if}
                    {:else if status.failed_targets?.[srv.id] || status.routes?.[srv.id]?.error}
                      <span class="route-error-badge">
                        {translateBackendMessage(status.failed_targets?.[srv.id] || status.routes?.[srv.id]?.error || '', $lang) || $t('routes.noSuitableDns')}
                      </span>
                    {:else}
                      <span class="route-inactive">{$t('routes.directConnection')}</span>
                    {/if}
                  </div>
                </div>
              </div>

              <!-- Provider Selector Dropdown -->
              <div class="service-selector">
                <span class="sel-label">{$t('routes.gatewayLabel')}</span>
                <select bind:value={targetProvider[srv.id]} disabled={!targetEnabled[srv.id]}>
                  <option value="auto">
                    {$t('routes.autoBestOption', { best: bestGlobalByService[srv.id]?.provider_name ? `${bestGlobalByService[srv.id]?.provider_name} — ${bestGlobalByService[srv.id]?.latency_ms} ms` : $t('routes.willBeSelected') })}
                  </option>

                  {#if targetProvider[srv.id] && targetProvider[srv.id] !== 'auto' && !isProviderInMainOptions(targetProvider[srv.id], srv.id, providers, probeMatrix, hideBrokenInSelectors)}
                    <option value={targetProvider[srv.id]}>
                      {getFallbackProviderLabel(targetProvider[srv.id], srv.id, providers, status, probeMatrix, $lang)}
                    </option>
                  {/if}

                  <optgroup label={$t('routes.workingServersGroup')}>
                    {#each providers as prov}
                      {#if prov.enabled && (!probeMatrix[`${prov.id}:${srv.id}`] || probeMatrix[`${prov.id}:${srv.id}`].is_clean)}
                        <option value={prov.id}>
                          {prov.name}
                          {#if probeMatrix[`${prov.id}:${srv.id}`]}
                            — {probeMatrix[`${prov.id}:${srv.id}`].latency_ms} ms
                          {/if}
                        </option>
                      {/if}
                    {/each}
                  </optgroup>

                  {#if !hideBrokenInSelectors}
                    <optgroup label={$t('routes.unavailableForServiceGroup')}>
                      {#each providers as prov}
                        {#if prov.enabled && probeMatrix[`${prov.id}:${srv.id}`] && !probeMatrix[`${prov.id}:${srv.id}`].is_clean}
                          <option value={prov.id} disabled={targetProvider[srv.id] !== prov.id}>
                            {$t('routes.unavailableReason', { name: prov.name, reason: probeMatrix[`${prov.id}:${srv.id}`].reason ? translateBackendMessage(probeMatrix[`${prov.id}:${srv.id}`].reason, $lang) : $t('common.unknownError') })}
                          </option>
                        {/if}
                      {/each}
                    </optgroup>
                  {/if}
                </select>
              </div>
            </div>
          {/each}
        </div>
      </div>

    <!-- 2. PROXY SHIELD & AI AGENTS TAB -->
    {:else}
      <div class="proxy-view">
        <!-- Local Gateway + Proxy Pool Grid (FlClash style, zero dead space) -->
        <div class="gateway-grid" bind:this={proxyCardEl}>
          <div class="proxy-banner gateway-card-flex">
            <div class="gateway-left-col">
              <div class="proxy-header">
                <span class="status-indicator" class:active={status.proxy_running}></span>
                <span class="proxy-title">{$t('proxy.gatewayTitle')}</span>
                <span class="tag-noroot has-tip" title={$t('proxy.failClosedTip')}>Fail-Closed</span>
                {#if status.proxy_running}
                  <button class="btn-copy btn-copy-compact" on:click={copyProxyEnv} title={$t('proxy.copyGatewayTip')}>
                    <span>{status.proxy_addr || `${localProxyHost}:${localProxyPort}`}</span>
                    <Copy size={13} />
                  </button>
                {/if}
              </div>

              <div class="gateway-addr-fields">
                <div class="port-field field-grow" class:field-invalid={localProxyHost.trim() !== '' && !isGatewayHostValid}>
                  <span>{$t('proxy.hostLabel')}</span>
                  <input
                    type="text"
                    class="host-input"
                    value={localProxyHost}
                    on:input={handleHostInput}
                    on:blur={() => {
                      if (isGatewayHostValid) {
                        void SetGatewayHost(localProxyHost);
                      }
                    }}
                    maxlength={gatewayIpMode === 'v4' ? 15 : 39}
                    inputmode={gatewayIpMode === 'v4' ? 'decimal' : 'text'}
                    placeholder={gatewayIpMode === 'v4' ? '127.0.0.1' : '::1'}
                    disabled={status.proxy_running}
                    aria-label={$t('proxy.hostLabel')}
                  />
                  <button
                    type="button"
                    class="ip-mode-badge"
                    disabled={status.proxy_running}
                    on:click={toggleGatewayIpMode}
                    title="IPv4 / IPv6"
                  >
                    {gatewayIpMode.toUpperCase()}
                  </button>
                </div>

                <label class="port-field field-port-grow" title={$t('proxy.portTip')}>
                  <span>{$t('proxy.portLabel')}</span>
                  <input
                    type="number"
                    min="1"
                    max="65535"
                    class="port-input"
                    bind:value={localProxyPort}
                    on:blur={() => {
                      const p = Number(localProxyPort);
                      if (p >= 1 && p <= 65535) {
                        void SetLocalProxyPort(p);
                      }
                    }}
                    disabled={status.proxy_running}
                    aria-label={$t('proxy.portAriaLabel')}
                  />
                </label>
              </div>
            </div>

            <button
              type="button"
              class="gateway-power-circle"
              class:running={status.proxy_running}
              on:click={async () => {
                if (!status.proxy_running && !isGatewayHostValid) {
                  errorMessage = gatewayIpMode === 'v4' ? 'Введите корректный IPv4-адрес шлюза' : 'Введите корректный IPv6-адрес шлюза';
                  return;
                }
                try {
                  const port = Number(localProxyPort) || 18080;
                  await SetGatewayHost(localProxyHost);
                  status = await ToggleProxy(!status.proxy_running, port);
                  await refreshAIApps();
                  void refreshLiveStatus();
                } catch (err) {
                  errorMessage = String(err);
                }
              }}
              title={status.proxy_running ? $t('proxy.stopGateway') : $t('proxy.startGateway')}
              aria-label={status.proxy_running ? $t('proxy.stopGateway') : $t('proxy.startGateway')}
            >
              {#if status.proxy_running}
                <Square size={18} fill="currentColor" />
              {:else}
                <Play size={20} fill="currentColor" />
              {/if}
            </button>
          </div>

          <div class="proxy-banner proxy-banner-stack pool-dash-card">
            <div class="proxy-banner-top">
              <div class="proxy-header">
                <Server size={15} />
                <span class="proxy-title">{$t('proxy.poolBtn')}</span>
                <span class="count-pill">{upstreamStrategy.toUpperCase()}</span>
              </div>

              <button
                type="button"
                class="icon-circle-btn"
                on:click={async () => {
                  showProxyEvents = true;
                  await refreshProxyEvents();
                }}
                title={$t('proxy.eventsTitle')}
                aria-label={$t('proxy.eventsTitle')}
              >
                <Activity size={15} />
              </button>
            </div>

            <button
              type="button"
              class="pool-dash-trigger"
              on:click={openPoolModal}
              title={$t('proxy.poolModalTitle')}
            >
              <span class="pool-dash-value">
                {#if upstreamPoolItems.length === 0}
                  {$t('proxy.notConfigured')}
                {:else}
                  <code>{upstreamPoolItems[0]}</code>
                  {#if upstreamPoolItems.length > 1}
                    <span class="count-pill">{$t('proxy.backupCount', { count: upstreamPoolItems.length - 1 })}</span>
                  {/if}
                {/if}
              </span>
              <ChevronRight size={16} />
            </button>
          </div>
        </div>

        <div class="vpn-note-bar">
          <p>
            {$t('proxy.vpnNotePrefix')} <code>AIRoute</code> {$t('proxy.vpnNoteSuffix')}
          </p>
          <p>{$t('proxy.launchHint')}</p>
        </div>

        <!-- AI Agents Integration -->
        <div class="section-card">
          <div class="section-header-row">
            <div>
              <h3>{$t('proxy.agentsTitle')}</h3>
              <p class="muted-text">{$t('proxy.agentsDescPrefix')} <code>{status.proxy_addr || `127.0.0.1:${localProxyPort || 18080}`}</code> {$t('proxy.agentsDescSuffix')}</p>
            </div>
            <button class="btn-secondary btn-sm" on:click={refreshAIApps}>{$t('common.refresh')}</button>
          </div>

          <div class="apps-list">
            <div class="app-row app-row-system">
              <div class="app-meta">
                <div class="app-title-line">
                  <strong>{$t('proxy.systemWideTitle')}</strong>
                </div>
                <div class="muted-text">{$t('proxy.systemWideDesc')}</div>
              </div>
              <div class="app-controls">
                <label
                  class="proxy-switch"
                  class:disabled={isTogglingSystemProxy}
                  title={$t('proxy.systemWideDesc')}
                >
                  <input
                    type="checkbox"
                    checked={systemProxyStatus.pacActive || systemProxyStatus.terminalActive}
                    disabled={isTogglingSystemProxy}
                    aria-label={$t('proxy.systemWideTitle')}
                    on:change={handleToggleSystemWideProxy}
                  />
                  <span class="proxy-switch-track">
                    <span class="proxy-switch-thumb"></span>
                  </span>
                  <span class="proxy-switch-label">
                    {systemProxyStatus.pacActive || systemProxyStatus.terminalActive ? 'ON' : 'OFF'}
                  </span>
                </label>
              </div>
            </div>

            {#each aiApps as appItem}
              <div class="app-row">
                <div class="app-meta">
                  <div class="app-title-line">
                    <strong>{appItem.name}</strong>
                    {#if appItem.installed}
                      <span class="badge badge-ok">{$t('proxy.installed')}</span>
                    {:else}
                      <span class="badge badge-muted">{$t('proxy.notFound')}</span>
                    {/if}
                    <span class="muted-text">{appItem.method}</span>
                  </div>
                  {#if appItem.installPath}
                    <div class="app-path">{appItem.installPath}</div>
                  {/if}
                  {#if appItem.note}
                    <div class="muted-text">{translateBackendMessage(appItem.note, $lang)}</div>
                  {/if}
                </div>

                <div class="app-controls">
                  {#if appItem.id !== 'claude-desktop' && appItem.installed && appItem.proxyEnabled}
                    <button
                      class="btn-app-launch"
                      disabled={busyAppId === appItem.id}
                      title={appItem.running ? $t('proxy.relaunchAppTip') : $t('proxy.launchAppTip')}
                      aria-label={$t('proxy.launchApp')}
                      on:click={() => handleLaunchApp(appItem)}
                    >
                      {#if appItem.running}
                        <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                          <path d="M21 12a9 9 0 1 1-2.64-6.36"></path>
                          <polyline points="21 3 21 9 15 9"></polyline>
                        </svg>
                      {:else}
                        <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                          <path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"></path>
                          <polyline points="15 3 21 3 21 9"></polyline>
                          <line x1="10" y1="14" x2="21" y2="3"></line>
                        </svg>
                      {/if}
                    </button>
                  {/if}
                  {#if appItem.id !== 'claude-desktop'}
                    <label
                      class="proxy-switch"
                      class:disabled={!appItem.installed || busyAppId === appItem.id}
                      title={appItem.proxyEnabled ? $t('proxy.disableProxy') : $t('proxy.enableProxy')}
                    >
                      <input
                        type="checkbox"
                        checked={appItem.proxyEnabled}
                        disabled={!appItem.installed || busyAppId === appItem.id}
                        aria-label={appItem.proxyEnabled ? $t('proxy.disableProxy') : $t('proxy.enableProxy')}
                        on:change={() => handleToggleAppProxy(appItem)}
                      />
                      <span class="proxy-switch-track">
                        <span class="proxy-switch-thumb"></span>
                      </span>
                      <span class="proxy-switch-label">{appItem.proxyEnabled ? 'ON' : 'OFF'}</span>
                    </label>
                  {/if}
                  <label
                    class="proxy-switch proxy-switch-danger"
                    class:disabled={!appItem.installed || busyAppId === appItem.id}
                    title={$t('proxy.killSwitchTip')}
                  >
                    <input
                      type="checkbox"
                      checked={appItem.killSwitchActive}
                      disabled={!appItem.installed || busyAppId === appItem.id}
                      aria-label={$t('proxy.killSwitchOff')}
                      on:change={() => handleToggleAppKillSwitch(appItem)}
                    />
                    <span class="proxy-switch-track">
                      <span class="proxy-switch-thumb"></span>
                    </span>
                    <span class="proxy-switch-label">{$t('proxy.killSwitchOff')}</span>
                  </label>
                </div>
              </div>
            {/each}
          </div>
        </div>

        <!-- Conflict Diagnostics -->
        <div class="section-card">
          <div class="section-header-row">
            <div>
              <h3>{$t('proxy.conflictsTitle')}</h3>
              <p class="muted-text">{$t('proxy.conflictsDesc')}</p>
            </div>
            <button class="btn-secondary btn-sm" disabled={isCheckingConflicts} on:click={refreshConflicts}>
              {isCheckingConflicts ? $t('common.checking') : $t('common.check')}
            </button>
          </div>

          {#if !conflicts || !conflicts.hasConflicts}
            <div class="diag-ok">{$t('proxy.noConflicts')}</div>
          {:else}
            <div class="diag-list">
              {#each conflicts.items as item}
                <div class="diag-item">
                  <strong>{translateBackendMessage(item.title, $lang)}</strong>
                  <p>{translateBackendMessage(item.detail, $lang)}</p>
                </div>
              {/each}
            </div>
          {/if}
        </div>
      </div>

      {/if}

    <!-- 3. SETTINGS TAB -->
    {:else if activeTab === 'settings'}
      <div class="settings-view">
        <div class="view-toolbar">
          <div class="toolbar-info">
            <h2>{$t('settings.title')}</h2>
            <p>{$t('settings.subtitle')}</p>
          </div>
        </div>

        <div class="settings-form">
          <div class="grouped-list">
            <div class="grouped-row">
              <div class="setting-desc">
                <span class="setting-title">{$t('settings.languageTitle')}</span>
                <span class="setting-sub">{$t('settings.languageSub')}</span>
              </div>
              <div class="lang-switcher lang-switcher-inline" role="group" aria-label={$t('nav.langLabel')}>
                <button type="button" class="lang-btn" class:active={$lang === 'en'} on:click={() => setLang('en')}>EN</button>
                <button type="button" class="lang-btn" class:active={$lang === 'ru'} on:click={() => setLang('ru')}>RU</button>
              </div>
            </div>

            <div class="grouped-row">
              <div class="setting-desc">
                <span class="setting-title">{$t('settings.themeTitle')}</span>
                <span class="setting-sub">{$t('settings.themeSub')}</span>
              </div>
              <div class="appearance-controls">
                <div class="lang-switcher lang-switcher-inline" role="group" aria-label={$t('settings.themeTitle')}>
                  <button type="button" class="lang-btn" class:active={themeMode === 'dark'} on:click={() => setThemeMode('dark')}>{$t('settings.themeDark')}</button>
                  <button type="button" class="lang-btn" class:active={themeMode === 'light'} on:click={() => setThemeMode('light')}>{$t('settings.themeLight')}</button>
                  <button type="button" class="lang-btn" class:active={themeMode === 'system'} on:click={() => setThemeMode('system')}>{$t('settings.themeSystem')}</button>
                </div>
                <div class="accent-dots" role="group" aria-label={$t('settings.accentTitle')}>
                  {#each ACCENT_PRESETS as preset}
                    <button
                      type="button"
                      class="accent-dot"
                      class:active={accentId === preset.id}
                      style="background-color: {preset.primary};"
                      on:click={() => setAccentColor(preset.id)}
                      aria-label={preset.id}
                    ></button>
                  {/each}
                </div>
              </div>
            </div>

            <div class="grouped-row">
              <div class="setting-desc">
                <span class="setting-title">{$t('settings.backupTitle')}</span>
                <span class="setting-sub">{$t('settings.backupSub')}</span>
              </div>
              <div class="backup-actions">
                <button type="button" class="btn-secondary btn-sm" on:click={handleExportConfig}>{$t('settings.exportBtn')}</button>
                <button type="button" class="btn-secondary btn-sm" on:click={() => importFileEl?.click()}>{$t('settings.importBtn')}</button>
                <input
                  bind:this={importFileEl}
                  type="file"
                  accept=".json,application/json"
                  style="display: none;"
                  on:change={handleImportConfigFile}
                />
              </div>
            </div>

            <div class="grouped-row">
              <div class="setting-desc">
                <span class="setting-title">{$t('settings.autostartTitle')}</span>
                <span class="setting-sub">{$t('settings.autostartSubPrefix')}<code>--minimized</code>{$t('settings.autostartSubSuffix')}</span>
              </div>
              <label class="custom-checkbox" title={autostartEnabled ? $t('settings.autostartDisableTip') : $t('settings.autostartEnableTip')}>
                <input
                  type="checkbox"
                  checked={autostartEnabled}
                  disabled={isTogglingAutostart}
                  on:change={handleToggleAutostart}
                />
                <span class="checkmark"></span>
              </label>
            </div>
          </div>

          <!-- Architecture Info -->
          <div class="setting-card info-card">
            <div class="setting-desc">
              <span class="setting-title">{$t('settings.aboutTitle')}</span>
              <span class="setting-sub">
                {$t('settings.aboutPart1')} <b>Smart Hosts Patcher</b>.
                {$t('settings.aboutPart2')} <code>hosts</code> {$t('settings.aboutPart3')}
              </span>
            </div>
          </div>
        </div>
      </div>
    {/if}
  </main>

  <footer class="app-footer">
    <div class="footer-badges">
      {#each ALL_SERVICES as svc}
        {@const res = liveStatusResults[svc.id]}
        <span
          class="s-badge s-badge-icon"
          class:ok={res && res.is_clean}
          class:fail={res && !res.is_clean}
          class:pending={isCheckingLiveStatus && !res}
          title={formatBadgeTooltip(svc.name, res, isCheckingLiveStatus && !res, $lang)}
        >
          <span class="mini-svc-icon">{@html SERVICE_ICONS[svc.id] || ''}</span>
          {#if isCheckingLiveStatus && !res}
            ...
          {:else if res?.is_clean}
            {res.latency_ms}ms
          {:else if res}
            {shortProbeError(res.reason)}
          {:else}
            --
          {/if}
        </span>
      {/each}
    </div>

    <div class="footer-controls">
      <span class="live-mode-pill">
        {status.proxy_running
          ? $t('routes.liveModeProxy')
          : status.patched_count > 0
            ? $t('routes.liveModeHosts')
            : $t('routes.liveModeSystem')}
      </span>
      <button
        type="button"
        class="btn-icon-sm"
        disabled={isCheckingLiveStatus}
        on:click={refreshLiveStatus}
        title={isCheckingLiveStatus ? $t('routes.liveStatusChecking') : $t('routes.liveStatusRefresh')}
        aria-label={$t('routes.liveStatusRefresh')}
      >
        <RefreshCw size={13} class={isCheckingLiveStatus ? 'spin' : ''} />
      </button>
    </div>
  </footer>

  <!-- Edit Provider Modal -->
  {#if showServersModal}
    <div class="sheet-backdrop" transition:fade={{ duration: 180 }} on:click|self={() => showServersModal = false} on:keydown={(e) => e.key === 'Escape' && (showServersModal = false)}>
      <div class="side-sheet side-sheet-wide" transition:fly={{ x: 480, duration: 220, opacity: 1 }}>
        <div class="modal-header">
          <span class="modal-title">{$t('nav.dnsGateways')} ({providers.length})</span>
          <div class="modal-head-actions">
            <button class="btn-action danger" disabled={isScanning || isApplying} on:click={handleResetProviders}><span>{$t('settings.resetDefaults')}</span></button>
            <button type="button" class="icon-close" on:click={() => showServersModal = false} aria-label={$t('common.close')}>
              <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2"><line x1="18" y1="6" x2="6" y2="18"></line><line x1="6" y1="6" x2="18" y2="18"></line></svg>
            </button>
          </div>
        </div>
        <div class="modal-body modal-scroll-body">
          <!-- Add Custom Server Section -->
          <div class="setting-card form-box">
            <div class="setting-desc">
              <span class="setting-title">{$t('settings.addCustomTitle')}</span>
              <span class="setting-sub">{$t('settings.addCustomSub')}</span>
            </div>

            <div class="add-grid">
              <input type="text" placeholder={$t('settings.newNamePlaceholder')} bind:value={newName} />
              <input type="text" placeholder={$t('settings.newEndpointPlaceholder')} bind:value={newEndpoint} />
              <input type="text" placeholder={$t('settings.newIpPlaceholder')} bind:value={newIP} />
              <button class="btn-primary" on:click={handleAddCustom}>
                <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2">
                  <line x1="12" y1="5" x2="12" y2="19"></line>
                  <line x1="5" y1="12" x2="19" y2="12"></line>
                </svg>
                <span>{$t('common.add')}</span>
              </button>
            </div>
          </div>


      <div class="servers-view">
        <div class="view-toolbar">
          <div class="toolbar-info">
            <h2>{$t('servers.title')}</h2>
            <p>{$t('servers.subtitle')}</p>
          </div>
          <div class="toolbar-controls">
            <label class="toggle-label">
              <input type="checkbox" bind:checked={hideBrokenServers} />
              <span>{$t('servers.hideBroken')}{#if hiddenServersCount > 0} ({hiddenServersCount}){/if}</span>
            </label>
            <button class="btn-action secondary" disabled={isSyncingCatalog || isScanning} on:click={handleSyncCatalog} title={$t('servers.syncCatalogTip')}>
              {#if isSyncingCatalog}
                <span class="mini-spinner"></span>
                <span>{$t('servers.syncing')}</span>
              {:else}
                <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2">
                  <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"></path>
                  <polyline points="7 10 12 15 17 10"></polyline>
                  <line x1="12" y1="15" x2="12" y2="3"></line>
                </svg>
                <span>{$t('servers.syncFromNetwork')}</span>
              {/if}
            </button>
            <button
              class="btn-primary"
              disabled={isScanning || isApplying || selectedServerTargets.length === 0}
              on:click={handleTestAll}
              title={selectedServerTargets.length === 0 ? $t('servers.testAllSelectTip') : $t('servers.testAllTip')}
            >
              <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" class:rotating={isScanning}>
                <polyline points="23 4 23 10 17 10"></polyline>
                <polyline points="1 20 1 14 7 14"></polyline>
                <path d="M3.51 9a9 9 0 0 1 14.85-3.36L23 10M1 14l4.64 4.36A9 9 0 0 0 20.49 15"></path>
              </svg>
              <span>{isScanning ? $t('servers.testingPing') : $t('servers.testAllPing')}</span>
            </button>
            {#if isScanning}
              <button class="btn-action danger" disabled={isCancelling} on:click={handleCancelProbe}>
                <span>{isCancelling ? $t('common.cancelling') : $t('common.cancel')}</span>
              </button>
            {/if}
          </div>
        </div>

        <!-- Target Filter Chips -->
        <div class="target-filter-bar">
          <span class="filter-bar-label">{$t('servers.testTargetsLabel')}</span>
          <div class="target-chips">
            {#each ALL_SERVICES as s}
              <button
                type="button"
                class="target-chip"
                class:active={selectedServerTargets.includes(s.id)}
                disabled={isScanning}
                on:click={() => toggleServerTestTarget(s.id)}
                title={s.name}
              >
                {s.shortName}
              </button>
            {/each}
            {#if selectedServerTargets.length < ALL_SERVICES.length}
              <button
                type="button"
                class="target-chip reset"
                disabled={isScanning}
                on:click={selectAllServerTestTargets}
                title={$t('servers.selectAllTargetsTip')}
              >
                {$t('common.all')}
              </button>
            {/if}
          </div>
        </div>

        {#if isScanning}
          <div class="scan-progress-box">
            <div class="scan-progress-info">
              <span>
                {#if probeProgress.total > 0}
                  {probeProgress.done} / {probeProgress.total}{#if probeProgress.current_name} — {probeProgress.current_name}{/if}
                {:else}
                  {$t('servers.initProbe')}
                {/if}
              </span>
              {#if probeProgress.total > 0}
                <span class="scan-progress-pct">{progressPercent}%</span>
              {/if}
            </div>
            <div class="scan-progress-track">
              <div
                class="scan-progress-fill"
                class:indeterminate={probeProgress.total === 0}
                style={probeProgress.total > 0 ? `width: ${progressPercent}%` : ''}
              ></div>
            </div>
          </div>
        {/if}

        <div class="provider-list">
          {#each filteredProviders as prov}
            <div class="provider-row" class:is-disabled={!prov.enabled}>
              <label class="custom-checkbox provider-enable-cb" title={prov.enabled ? $t('servers.disableServerTip') : $t('servers.enableServerTip')}>
                <input
                  type="checkbox"
                  checked={prov.enabled}
                  disabled={isScanning || isApplying}
                  on:change={() => handleToggleProvider(prov.id, prov.enabled)}
                />
                <span class="checkmark"></span>
              </label>

              <div class="provider-lead">
                <div class="provider-title">
                  <span class="provider-name">{prov.name}</span>
                  <span class="tag-kind">{prov.kind.toUpperCase()}</span>
                  {#if prov.is_custom}
                    <span class="tag-custom">{$t('servers.customBadge')}</span>
                  {/if}
                  {#if !prov.enabled}
                    <span class="tag-disabled">{$t('servers.disabledBadge')}</span>
                  {/if}

                  <!-- Coverage Badge -->
                  {#if activeServerServices.length > 0 && serverStats[prov.id] && serverStats[prov.id].tested}
                    <span
                      class="coverage-badge"
                      class:full={serverStats[prov.id].workingCount === activeServerServices.length}
                      class:partial={serverStats[prov.id].workingCount > 0 && serverStats[prov.id].workingCount < activeServerServices.length}
                      class:none={serverStats[prov.id].workingCount === 0}
                    >
                      {$t('servers.coverage', { working: serverStats[prov.id].workingCount, total: activeServerServices.length })}
                    </span>
                  {/if}
                </div>

                <span class="provider-endpoint">{prov.endpoint}</span>

                <!-- Service Badges (filtered by selectedServerTargets) -->
                {#if activeServerServices.length > 0}
                  <div class="service-badges">
                    {#each activeServerServices as s}
                      <span
                        class="s-badge s-badge-icon"
                        class:ok={probeMatrix[`${prov.id}:${s.id}`]?.is_clean}
                        class:fail={probeMatrix[`${prov.id}:${s.id}`] && !probeMatrix[`${prov.id}:${s.id}`]?.is_clean}
                        class:pending={probingProviders.has(prov.id)}
                        title={formatBadgeTooltip(s.name, probeMatrix[`${prov.id}:${s.id}`], probingProviders.has(prov.id), $lang)}
                      >
                        <span class="mini-svc-icon">{@html SERVICE_ICONS[s.id] || ''}</span>
                        {#if probingProviders.has(prov.id)}
                          ...
                        {:else if probeMatrix[`${prov.id}:${s.id}`]?.is_clean}
                          {probeMatrix[`${prov.id}:${s.id}`].latency_ms}ms
                        {:else if probeMatrix[`${prov.id}:${s.id}`]}
                          {shortProbeError(probeMatrix[`${prov.id}:${s.id}`].reason)}
                        {:else}
                          -
                        {/if}
                      </span>
                    {/each}
                  </div>
                {/if}
              </div>

              <div class="provider-meta">
                {#if probingProviders.has(prov.id)}
                  <div class="badge-probing">
                    <span class="mini-spinner"></span>
                    <span>{$t('servers.pingEllipsis')}</span>
                  </div>
                {:else if serverStats[prov.id] && serverStats[prov.id].workingCount > 0}
                  <div class="latency-container" title={$t('servers.avgLatencyTip', { avg: serverStats[prov.id].avgLat, min: serverStats[prov.id].minLat })}>
                    <span
                      class="latency-badge"
                      class:fast={serverStats[prov.id].workingCount >= Math.min(3, activeServerServices.length) && serverStats[prov.id].avgLat < 100}
                      class:med={serverStats[prov.id].workingCount >= Math.min(3, activeServerServices.length) && serverStats[prov.id].avgLat >= 100}
                      class:warn={serverStats[prov.id].workingCount < Math.min(3, activeServerServices.length)}
                    >
                      ~{serverStats[prov.id].avgLat} ms
                    </span>
                  </div>
                {:else if serverStats[prov.id] && serverStats[prov.id].tested && serverStats[prov.id].workingCount === 0}
                  <span class="latency-badge bad" title={serverStats[prov.id].reason}>
                    {$t('common.unavailable')}
                  </span>
                {/if}

                <button
                  class="btn-apply-all"
                  disabled={isApplying || isScanning || !prov.enabled}
                  on:click={() => handleApplyProviderToAll(prov.id)}
                  title={$t('servers.applyToAllTip')}
                >
                  <svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2">
                    <polyline points="20 6 9 17 4 12"></polyline>
                  </svg>
                  <span>{$t('servers.applyToAll')}</span>
                </button>

                <!-- Copy Endpoint Button -->
                <button class="btn-icon" on:click={() => copyProviderEndpoint(prov)} title={$t('servers.copyEndpointTip')}>
                  <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2">
                    <rect x="9" y="9" width="13" height="13" rx="2" ry="2"></rect>
                    <path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"></path>
                  </svg>
                </button>

                <!-- Edit Server Button -->
                <button class="btn-icon" on:click={() => openEditModal(prov)} title={$t('servers.editServerTip')}>
                  <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2">
                    <path d="M11 4H4a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7"></path>
                    <path d="M18.5 2.5a2.121 2.121 0 0 1 3 3L12 15l-4 1 1-4 9.5-9.5z"></path>
                  </svg>
                </button>

                <!-- Delete Server Button (available for any provider) -->
                <button class="btn-del" disabled={isScanning || isApplying} on:click={() => handleRemove(prov.id)} title={$t('servers.deleteServerTip')}>
                  <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2">
                    <polyline points="3 6 5 6 21 6"></polyline>
                    <path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6m3 0V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"></path>
                  </svg>
                </button>
              </div>
            </div>
          {/each}
        </div>
      </div>


        </div>
      </div>
    </div>
  {/if}

  {#if isEditModalOpen && editingProvider}
    <div class="modal-backdrop" on:click|self={closeEditModal} on:keydown={(e) => e.key === 'Escape' && closeEditModal()}>
      <div class="modal-content">
        <div class="modal-header">
          <span class="modal-title">{$t('modal.editServerTitle')}</span>
          <button class="icon-close" on:click={closeEditModal} aria-label={$t('common.close')}>
            <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2">
              <line x1="18" y1="6" x2="6" y2="18"></line>
              <line x1="6" y1="6" x2="18" y2="18"></line>
            </svg>
          </button>
        </div>

        <div class="modal-body">
          <div class="form-group">
            <label class="form-label" for="edit-name">{$t('modal.serverNameLabel')}</label>
            <input id="edit-name" type="text" bind:value={editName} placeholder={$t('modal.serverNamePlaceholder')} />
          </div>

          <div class="form-group">
            <label class="form-label" for="edit-ep">{$t('modal.endpointLabel')}</label>
            <input id="edit-ep" type="text" bind:value={editEndpoint} placeholder="https://domain.tld/dns-query" />
          </div>

          <div class="form-group">
            <label class="form-label" for="edit-gw">{$t('modal.gatewaysLabel')}</label>
            <input id="edit-gw" type="text" bind:value={editGateways} placeholder="5.129.221.64, 5.129.221.79" />
          </div>

          <div class="form-row">
            <div class="form-group half">
              <label class="form-label" for="edit-kind">{$t('modal.protocolLabel')}</label>
              <select id="edit-kind" bind:value={editKind}>
                <option value="doh">{$t('modal.protocolDoh')}</option>
                <option value="udp">{$t('modal.protocolUdp')}</option>
              </select>
            </div>

            <div class="form-group half checkbox-group">
              <label class="custom-checkbox">
                <input type="checkbox" bind:checked={editEnabled} />
                <span class="checkmark"></span>
                <span class="cb-label">{$t('modal.serverEnabled')}</span>
              </label>
            </div>
          </div>
        </div>

        <div class="modal-footer">
          <button class="btn-action secondary" on:click={closeEditModal}>{$t('common.cancel')}</button>
          <button class="btn-action primary" on:click={handleSaveEditedProvider}>{$t('common.save')}</button>
        </div>
      </div>
    </div>
  {/if}

  {#if showPoolModal}
    <div class="sheet-backdrop" transition:fade={{ duration: 180 }} on:click|self={() => showPoolModal = false} on:keydown={(e) => e.key === 'Escape' && (showPoolModal = false)}>
      <div class="side-sheet" transition:fly={{ x: 460, duration: 220, opacity: 1 }}>
        <div class="modal-header">
          <span class="modal-title">{$t('proxy.poolModalTitle')}</span>
          <button type="button" class="icon-close" on:click={() => showPoolModal = false} aria-label={$t('common.close')}>
            <X size={16} />
          </button>
        </div>

        <div class="modal-body modal-scroll-body">
          <div class="form-group">
            <span class="form-label">{$t('proxy.strategyLabel')}</span>
            <div class="custom-select-wrap">
              <button
                type="button"
                class="custom-select-trigger"
                on:click|stopPropagation={() => showStrategyMenu = !showStrategyMenu}
              >
                <span>
                  {#if upstreamStrategy === 'lha'}
                    {$t('proxy.strategyLHA')}
                  {:else if upstreamStrategy === 'dh'}
                    {$t('proxy.strategyDH')}
                  {:else}
                    {$t('proxy.strategyHA')}
                  {/if}
                </span>
                <ChevronDown size={15} />
              </button>
              {#if showStrategyMenu}
                <div class="custom-select-menu" role="listbox" on:click|stopPropagation>
                  {#each [
                    { id: 'ha', label: $t('proxy.strategyHA') },
                    { id: 'lha', label: $t('proxy.strategyLHA') },
                    { id: 'dh', label: $t('proxy.strategyDH') }
                  ] as opt}
                    <button
                      type="button"
                      class="custom-select-option"
                      class:selected={upstreamStrategy === opt.id}
                      on:click={() => selectPoolStrategy(opt.id)}
                    >
                      <span>{opt.label}</span>
                      {#if upstreamStrategy === opt.id}
                        <Check size={14} />
                      {/if}
                    </button>
                  {/each}
                </div>
              {/if}
            </div>
          </div>

          <div class="pool-mode-tabs">
            <div class="lang-switcher lang-switcher-inline" role="group">
              <button type="button" class="lang-btn" class:active={poolInputMode === 'line'} on:click={() => poolInputMode = 'line'}>{$t('proxy.poolModeLine')}</button>
              <button type="button" class="lang-btn" class:active={poolInputMode === 'fields'} on:click={() => poolInputMode = 'fields'}>{$t('proxy.poolModeFields')}</button>
            </div>
            <button
              type="button"
              class="icon-circle-btn"
              class:active={showProxyFormatHelp}
              title={$t('proxy.formatsTip')}
              aria-label={$t('proxy.formatsTip')}
              on:click|stopPropagation={() => showProxyFormatHelp = !showProxyFormatHelp}
            >
              <HelpCircle size={15} />
            </button>
          </div>

          {#if poolInputMode === 'line'}
            <div class="pool-add-row">
              <input
                type="text"
                bind:value={poolNewProxy}
                placeholder={$t('proxy.poolAddPlaceholder')}
                on:keydown={(e) => e.key === 'Enter' && addPoolProxy()}
              />
              <button type="button" class="btn-action primary" on:click={addPoolProxy}>{$t('proxy.addBtn')}</button>
            </div>
          {:else}
            <div class="pool-fields-box">
              <div class="pool-host-mode-row">
                <span class="form-label">Формат адреса</span>
                <div class="lang-switcher lang-switcher-inline" role="group">
                  <button type="button" class="lang-btn" class:active={poolHostMode === 'v4'} on:click={() => { poolHostMode = 'v4'; poolFieldHost = formatIPv4Input(poolFieldHost, ''); }}>IPv4</button>
                  <button type="button" class="lang-btn" class:active={poolHostMode === 'v6'} on:click={() => { poolHostMode = 'v6'; poolFieldHost = formatIPv6Input(poolFieldHost); }}>IPv6</button>
                  <button type="button" class="lang-btn" class:active={poolHostMode === 'host'} on:click={() => poolHostMode = 'host'}>Host</button>
                </div>
              </div>
              <div class="pool-fields-row1">
                <select bind:value={poolFieldScheme} aria-label="Protocol">
                  <option value="socks5h">SOCKS5H</option>
                  <option value="socks5">SOCKS5</option>
                  <option value="http">HTTP</option>
                  <option value="https">HTTPS</option>
                </select>
                <input
                  type="text"
                  placeholder={poolHostMode === 'v4' ? '1.2.3.4' : poolHostMode === 'v6' ? '2001:db8::1' : 'proxy.example.com'}
                  value={poolFieldHost}
                  on:input={handlePoolHostInput}
                  maxlength={poolHostMode === 'v4' ? 32 : 128}
                />
                <input
                  type="text"
                  inputmode="numeric"
                  placeholder="Port"
                  value={poolFieldPort}
                  on:input={handlePoolPortInput}
                  maxlength="5"
                />
              </div>
              <div class="pool-fields-row2">
                <input type="text" placeholder={$t('proxy.fieldUser')} bind:value={poolFieldUser} />
                <input type="password" placeholder={$t('proxy.fieldPass')} bind:value={poolFieldPass} />
                <button type="button" class="btn-action primary" on:click={addPoolProxy}>{$t('proxy.addBtn')}</button>
              </div>
            </div>
          {/if}

          {#if showProxyFormatHelp}
            <div class="pool-format-help" on:click|stopPropagation role="region">
              <div><span class="fmt-label">{$t('proxy.fmtSocks5hLabel')}</span> <code>socks5h://user:pass@host:1080</code></div>
              <div><span class="fmt-label">{$t('proxy.fmtOtherLabel')}</span> <code>socks5://...</code>, <code>http://...</code>, <code>https://...</code></div>
              <div><span class="fmt-label">{$t('proxy.fmtShortLabel')}</span> <code>ip:port:user:pass</code> / <code>user:pass@ip:port</code></div>
            </div>
          {/if}

          {#if poolDraftList.length === 0}
            <p class="muted-text">{$t('proxy.poolEmpty')}</p>
          {:else}
            <div class="pool-cards-list">
              {#each poolDraftList as item, idx}
                <div class="pool-row-card">
                  <div class="pool-row-top">
                    <span class="pool-idx">{idx + 1}</span>
                    <code class="pool-addr">{item}</code>
                    <div class="pool-actions">
                      <button
                        type="button"
                        class="btn-secondary btn-sm icon-only-btn"
                        disabled={testingPoolItem !== ''}
                        on:click={() => testPoolProxy(item)}
                        title={$t('proxy.testTip')}
                      >
                        <RefreshCw size={13} class={testingPoolItem === item ? 'rotating' : ''} />
                      </button>
                      <button type="button" class="btn-secondary btn-sm icon-only-btn" disabled={idx === 0} on:click={() => movePoolProxy(idx, -1)}>
                        <ArrowUp size={13} />
                      </button>
                      <button type="button" class="btn-secondary btn-sm icon-only-btn" disabled={idx === poolDraftList.length - 1} on:click={() => movePoolProxy(idx, 1)}>
                        <ArrowDown size={13} />
                      </button>
                      <button type="button" class="btn-secondary btn-sm icon-only-btn" on:click={() => removePoolProxy(idx)}>
                        <Trash2 size={13} />
                      </button>
                    </div>
                  </div>
                  {#if proxyPoolResults[item]?.length}
                    <div class="service-badges">
                      {#each proxyPoolResults[item] as res}
                        <span
                          class="s-badge s-badge-icon"
                          class:ok={res.is_clean}
                          class:fail={!res.is_clean}
                          title={formatBadgeTooltip(ALL_SERVICES.find(x => x.id === res.target)?.name || res.target, res, false, $lang)}
                        >
                          <span class="mini-svc-icon">{@html SERVICE_ICONS[res.target] || ''}</span>
                          {res.is_clean ? `${res.latency_ms}ms` : shortProbeError(res.reason)}
                        </span>
                      {/each}
                    </div>
                  {/if}
                </div>
              {/each}
            </div>
          {/if}
        </div>

        <div class="modal-footer">
          <button class="btn-action secondary" on:click={() => showPoolModal = false}>{$t('common.cancel')}</button>
          <button class="btn-action primary" on:click={savePoolModal}>{$t('common.save')}</button>
        </div>
      </div>
    </div>
  {/if}

  {#if showProxyEvents}
    <div class="sheet-backdrop" transition:fade={{ duration: 180 }} on:click|self={() => showProxyEvents = false} on:keydown={(e) => e.key === 'Escape' && (showProxyEvents = false)}>
      <div class="side-sheet" transition:fly={{ x: 460, duration: 220, opacity: 1 }}>
        <div class="modal-header">
          <span class="modal-title">{$t('proxy.eventsTitle')}</span>
          <div class="modal-head-actions">
            <button type="button" class="btn-secondary btn-sm" on:click={refreshProxyEvents}>{$t('proxy.eventsRefresh')}</button>
            <button type="button" class="icon-close" on:click={() => showProxyEvents = false} aria-label={$t('common.close')}>
              <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2">
                <line x1="18" y1="6" x2="6" y2="18"></line>
                <line x1="6" y1="6" x2="18" y2="18"></line>
              </svg>
            </button>
          </div>
        </div>

        <div class="modal-body modal-scroll-body">
          <div class="tunnels-section">
            <div class="tunnels-head">{$t('proxy.activeTunnelsTitle')} ({activeTunnels.length})</div>
            {#if activeTunnels.length === 0}
              <p class="muted-text">{$t('proxy.noActiveTunnels')}</p>
            {:else}
              <div class="proxy-events-list tunnels-list">
                {#each activeTunnels as t}
                  <div class="proxy-event-row">
                    <span class="ev-action">{t.host}</span>
                    <code class="ev-route">{t.route}</code>
                    <span class="ev-detail">{t.duration_sec}s</span>
                  </div>
                {/each}
              </div>
            {/if}
          </div>

          <div class="tunnels-head" style="margin-top: 12px;">{$t('proxy.eventsTitle')}</div>
          {#if proxyEvents.length === 0}
            <p class="muted-text">{$t('proxy.eventsEmpty')}</p>
          {:else}
            <div class="proxy-events-list">
              {#each proxyEvents as ev}
                <div class="proxy-event-row">
                  <span class="ev-action">{ev.action}</span>
                  {#if ev.host}<span class="ev-host">{ev.host}</span>{/if}
                  {#if ev.route}<code class="ev-route">{ev.route}</code>{/if}
                  {#if ev.detail}<span class="ev-detail">{ev.detail}</span>{/if}
                </div>
              {/each}
            </div>
          {/if}
        </div>
      </div>
    </div>
  {/if}
</div>

<style>
  .app-layout {
    display: flex;
    flex-direction: column;
    height: 100vh;
    width: 100%;
    overflow: hidden;
  }

  /* Header */
  .navbar {
    position: relative;
    display: flex;
    justify-content: center;
    align-items: center;
    padding: 12px 24px;
    background-color: var(--bg-surface);
    border-bottom: 1px solid var(--border);
  }

  .lang-switcher {
    position: absolute;
    right: 24px;
    display: flex;
    gap: 2px;
    background-color: var(--bg-app);
    padding: 2px;
    border-radius: 6px;
    border: 1px solid var(--border);
  }

  .lang-switcher-inline {
    position: static;
    flex-shrink: 0;
  }

  .lang-btn {
    color: var(--text-secondary);
    padding: 4px 9px;
    border-radius: 4px;
    font-size: 11px;
    font-weight: 600;
    letter-spacing: 0.03em;
    cursor: pointer;
    background: transparent;
  }

  .lang-btn:hover {
    color: var(--text-primary);
    background-color: var(--bg-surface-hover);
  }

  .lang-btn.active {
    color: #fff;
    background-color: var(--primary);
  }

  .nav-links {
    display: flex;
    gap: 6px;
    background-color: var(--bg-app);
    padding: 3px;
    border-radius: 8px;
    border: 1px solid var(--border);
  }

  .nav-item {
    color: var(--text-secondary);
    padding: 6px 14px;
    border-radius: 6px;
    font-size: 13px;
    cursor: pointer;
    background: transparent;
  }

  .nav-item:hover {
    color: var(--text-primary);
    background-color: var(--bg-surface-hover);
  }

  .nav-item.active {
    color: #fff;
    background-color: var(--primary);
  }

  .count-pill {
    background-color: rgba(255, 255, 255, 0.15);
    font-size: 11px;
    padding: 1px 6px;
    border-radius: 10px;
  }

  /* Notifications */
  .notification-bar {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 9px 20px;
    font-size: 13px;
    border-bottom: 1px solid transparent;
  }

  .notification-bar.error {
    background-color: var(--danger-bg);
    color: var(--danger);
    border-bottom-color: rgba(239, 68, 68, 0.2);
  }

  .notification-bar.success {
    background-color: var(--success-bg);
    color: var(--success);
    border-bottom-color: rgba(16, 185, 129, 0.2);
  }

  .icon-close {
    margin-left: auto;
    color: inherit;
    opacity: 0.7;
    padding: 2px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }
  .icon-close:hover { opacity: 1; }

  /* View Body */
  .view-body {
    flex: 1;
    overflow-y: auto;
    overflow-x: hidden;
    padding: 20px 24px;
  }

  /* Status Hero */
  .status-hero {
    position: relative;
    overflow: hidden;
    background-color: var(--bg-surface);
    border: 1px solid var(--border);
    border-radius: 12px;
    padding: 16px 20px;
    display: flex;
    justify-content: space-between;
    align-items: center;
    margin-bottom: 14px;
    gap: 16px;
  }

  .hero-left {
    min-width: 0;
    flex: 1;
  }

  .hero-title-row {
    display: flex;
    align-items: center;
    gap: 10px;
    margin-bottom: 4px;
  }

  .status-indicator {
    width: 10px;
    height: 10px;
    flex-shrink: 0;
    border-radius: 50%;
    background-color: var(--text-muted);
  }

  .status-indicator.active {
    background-color: var(--success);
    box-shadow: 0 0 10px var(--success-glow);
  }

  .hero-title {
    font-size: 15px;
    font-weight: 600;
    color: var(--text-primary);
  }

  .hero-subline {
    height: 18px;
    line-height: 18px;
    font-size: 12px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .hero-path {
    color: var(--text-muted);
    font-family: monospace;
  }

  .hero-path span {
    color: var(--text-secondary);
  }

  .hero-progress-text {
    color: var(--primary-hover);
    font-weight: 500;
  }

  .hero-progress-track {
    position: absolute;
    left: 0;
    right: 0;
    bottom: 0;
    height: 3px;
    background-color: rgba(59, 130, 246, 0.14);
    overflow: hidden;
  }

  .hero-progress-fill {
    height: 100%;
    background-color: var(--primary);
    transition: width 0.2s ease;
  }

  .hero-progress-fill.indeterminate {
    width: 35%;
    animation: indeterminateSlide 1.2s ease-in-out infinite;
  }

  @keyframes indeterminateSlide {
    0% { transform: translateX(-100%); }
    100% { transform: translateX(380%); }
  }

  .hero-actions {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
    flex-shrink: 0;
  }

  .btn-action {
    padding: 8px 13px;
    font-size: 13px;
    border-radius: 8px;
    white-space: nowrap;
  }

  .btn-action.primary {
    background-color: var(--primary);
    color: #fff;
  }
  .btn-action.primary :global(.mini-spinner) {
    border-color: rgba(255, 255, 255, 0.35);
    border-top-color: #ffffff;
  }
  .btn-action.primary:hover { background-color: var(--primary-hover); }

  .btn-action.secondary {
    background-color: var(--bg-card);
    color: var(--text-primary);
    border: 1px solid var(--border);
  }
  .btn-action.secondary:hover { background-color: var(--bg-surface-hover); }

  .btn-action.danger {
    background-color: var(--danger-bg);
    color: var(--danger);
    border: 1px solid rgba(239, 68, 68, 0.2);
  }
  .btn-action.danger:hover { background-color: rgba(239, 68, 68, 0.2); }

  .routes-filter-row {
    margin-top: 12px;
    margin-bottom: 12px;
    display: flex;
    align-items: center;
    font-size: 12px;
    color: var(--text-muted);
  }

  /* Service Cards */
  .service-list {
    display: flex;
    flex-direction: column;
    gap: 10px;
    margin-bottom: 20px;
  }

  .service-card {
    background-color: var(--bg-card);
    border: 1px solid var(--border);
    border-radius: 10px;
    padding: 14px 18px;
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 16px;
    transition: all 0.15s ease;
  }

  .service-card.disabled {
    opacity: 0.65;
  }

  .service-lead {
    display: flex;
    align-items: flex-start;
    gap: 14px;
    flex: 1;
    min-width: 0;
  }

  /* Custom Checkbox */
  .custom-checkbox {
    position: relative;
    cursor: pointer;
    display: flex;
    align-items: center;
    margin-top: 2px;
    gap: 8px;
  }

  .custom-checkbox input {
    position: absolute;
    opacity: 0;
    cursor: pointer;
    height: 0;
    width: 0;
  }

  .checkmark {
    width: 18px;
    height: 18px;
    background-color: var(--bg-surface);
    border: 1px solid var(--border);
    border-radius: 4px;
    display: inline-block;
    transition: all 0.15s ease;
  }

  .custom-checkbox:hover input ~ .checkmark {
    border-color: var(--primary);
  }

  .custom-checkbox input:checked ~ .checkmark {
    background-color: var(--primary);
    border-color: var(--primary);
  }

  .checkmark:after {
    content: "";
    position: absolute;
    display: none;
  }

  .custom-checkbox input:checked ~ .checkmark:after {
    display: block;
    left: 6px;
    top: 2px;
    width: 4px;
    height: 9px;
    border: solid white;
    border-width: 0 2px 2px 0;
    transform: rotate(45deg);
  }

  .cb-label {
    font-size: 13px;
    color: var(--text-primary);
  }

  .service-info {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .service-name-row {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .service-name {
    font-size: 14px;
    font-weight: 600;
    color: var(--text-primary);
  }

  .badge-active {
    font-size: 10px;
    font-weight: 600;
    background-color: var(--success-bg);
    color: var(--success);
    padding: 1px 6px;
    border-radius: 4px;
    white-space: nowrap;
    flex-shrink: 0;
  }

  .service-domains {
    font-size: 12px;
    color: var(--text-muted);
  }

  .current-route-info {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
    font-size: 12px;
    margin-top: 3px;
  }

  .route-ip {
    color: var(--primary-hover);
    font-family: monospace;
    font-weight: 500;
    white-space: nowrap;
  }

  .route-prov {
    color: var(--text-secondary);
  }

  .route-lat {
    color: var(--success);
    font-weight: 600;
    background-color: var(--success-bg);
    padding: 1px 6px;
    border-radius: 4px;
    white-space: nowrap;
  }

  .route-inactive {
    color: var(--text-muted);
    font-style: italic;
  }

  .route-error-badge {
    display: inline-flex;
    align-items: center;
    font-size: 11px;
    font-weight: 600;
    color: var(--danger);
    background-color: var(--danger-bg);
    border: 1px solid rgba(239, 68, 68, 0.25);
    padding: 2px 8px;
    border-radius: 5px;
  }

  .sep {
    color: var(--border);
  }

  .service-selector {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 280px;
    min-width: 280px;
    max-width: 280px;
    flex-shrink: 0;
  }

  .sel-label {
    font-size: 12px;
    color: var(--text-secondary);
    white-space: nowrap;
    flex-shrink: 0;
  }

  .service-selector select {
    flex: 1;
    min-width: 0;
    width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  /* Proxy Banner */
  .proxy-banner {
    background-color: var(--bg-surface);
    border: 1px solid var(--border);
    border-radius: 12px;
    padding: 16px 20px;
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 16px;
  }

  .proxy-info {
    flex: 1;
    min-width: 0;
  }

  .proxy-header {
    display: flex;
    align-items: center;
    gap: 10px;
    margin-bottom: 4px;
  }

  .proxy-title {
    font-size: 14px;
    font-weight: 600;
    color: var(--text-primary);
  }

  .tag-noroot {
    font-size: 10px;
    font-weight: 700;
    background-color: rgba(245, 158, 11, 0.15);
    color: var(--warning);
    padding: 2px 7px;
    border-radius: 4px;
  }

  .proxy-desc {
    font-size: 12px;
    color: var(--text-secondary);
    line-height: 1.4;
  }

  .proxy-desc code {
    background-color: var(--bg-card);
    padding: 2px 5px;
    border-radius: 4px;
    color: var(--primary-hover);
    font-size: 11px;
  }

  .proxy-upstream {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px;
    margin-top: 10px;
  }

  .proxy-upstream-input {
    flex: 1;
    min-width: 0;
    background-color: var(--bg-card);
    border: 1px solid var(--border);
    border-radius: 6px;
    padding: 6px 10px;
    color: var(--text-primary);
    font-size: 12px;
    outline: none;
  }

  .proxy-upstream-input:focus {
    border-color: var(--primary);
  }

  .proxy-actions {
    display: flex;
    align-items: center;
    gap: 10px;
    flex-shrink: 0;
  }

  .btn-copy {
    background-color: var(--bg-card);
    border: 1px solid var(--border);
    color: var(--text-primary);
    padding: 8px 12px;
    font-size: 12px;
    font-family: monospace;
    border-radius: 6px;
  }
  .btn-copy:hover { border-color: var(--primary); }

  .btn-toggle-proxy {
    padding: 8px 16px;
    font-size: 13px;
    background-color: var(--bg-card);
    border: 1px solid var(--border);
    color: var(--text-primary);
    border-radius: 8px;
  }

  .btn-toggle-proxy.active {
    background-color: var(--success-bg);
    border-color: var(--success);
    color: var(--success);
  }

  /* Toolbar */
  .view-toolbar {
    display: flex;
    justify-content: space-between;
    align-items: center;
    margin-bottom: 12px;
    gap: 14px;
    flex-wrap: wrap;
  }

  .toolbar-controls {
    display: flex;
    align-items: center;
    gap: 10px;
    flex-wrap: wrap;
  }

  .toggle-label {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 12px;
    color: var(--text-secondary);
    cursor: pointer;
  }

  .toolbar-info h2 {
    font-size: 16px;
    font-weight: 600;
    color: var(--text-primary);
  }

  .toolbar-info p {
    font-size: 12px;
    color: var(--text-muted);
  }

  .btn-primary {
    background-color: var(--primary);
    color: #fff;
    padding: 8px 16px;
    font-size: 13px;
    white-space: nowrap;
  }
  .btn-primary:hover { background-color: var(--primary-hover); }

  /* Target Filter Bar */
  .target-filter-bar {
    display: flex;
    align-items: center;
    gap: 10px;
    flex-wrap: wrap;
    background-color: var(--bg-surface);
    border: 1px solid var(--border);
    border-radius: 10px;
    padding: 10px 14px;
    margin-bottom: 12px;
  }

  .filter-bar-label {
    font-size: 12px;
    color: var(--text-secondary);
    white-space: nowrap;
  }

  .target-chips {
    display: flex;
    align-items: center;
    gap: 6px;
    flex-wrap: wrap;
  }

  .target-chip {
    padding: 4px 10px;
    font-size: 12px;
    font-weight: 500;
    border-radius: 6px;
    background-color: var(--bg-card);
    border: 1px solid var(--border);
    color: var(--text-secondary);
  }

  .target-chip:hover {
    color: var(--text-primary);
    border-color: var(--primary);
  }

  .target-chip.active {
    background-color: var(--primary-glow);
    border-color: var(--primary);
    color: var(--primary-hover);
    font-weight: 600;
  }

  .target-chip.reset {
    border-style: dashed;
    color: var(--text-muted);
  }

  /* Scan Progress Box */
  .scan-progress-box {
    background-color: var(--bg-surface);
    border: 1px solid var(--border);
    border-radius: 10px;
    padding: 10px 14px;
    margin-bottom: 12px;
    display: flex;
    flex-direction: column;
    gap: 7px;
  }

  .scan-progress-info {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 12px;
    font-size: 12px;
    color: var(--primary-hover);
    font-weight: 500;
  }

  .scan-progress-pct {
    font-family: monospace;
    color: var(--text-secondary);
  }

  .scan-progress-track {
    height: 4px;
    border-radius: 2px;
    background-color: rgba(59, 130, 246, 0.14);
    overflow: hidden;
  }

  .scan-progress-fill {
    height: 100%;
    background-color: var(--primary);
    transition: width 0.2s ease;
  }

  .scan-progress-fill.indeterminate {
    width: 35%;
    animation: indeterminateSlide 1.2s ease-in-out infinite;
  }

  /* Providers List */
  .provider-list {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .provider-row {
    background-color: var(--bg-card);
    border: 1px solid var(--border);
    border-radius: 10px;
    padding: 12px 18px;
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 14px;
    transition: all 0.15s ease;
  }

  .provider-row.is-disabled {
    opacity: 0.55;
  }

  .provider-enable-cb {
    flex-shrink: 0;
    margin-top: 0;
  }

  .provider-lead {
    display: flex;
    flex-direction: column;
    gap: 4px;
    flex: 1;
    min-width: 0;
  }

  .provider-title {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
  }

  .provider-name {
    font-size: 14px;
    font-weight: 600;
    color: var(--text-primary);
  }

  .tag-kind {
    font-size: 10px;
    font-weight: 700;
    color: var(--text-muted);
    background-color: var(--bg-surface);
    padding: 2px 6px;
    border-radius: 4px;
  }

  .tag-custom {
    font-size: 10px;
    font-weight: 700;
    color: var(--warning);
    background-color: var(--warning-bg);
    padding: 2px 6px;
    border-radius: 4px;
  }

  .tag-disabled {
    font-size: 10px;
    font-weight: 700;
    color: var(--danger);
    background-color: var(--danger-bg);
    padding: 2px 6px;
    border-radius: 4px;
  }

  .coverage-badge {
    font-size: 11px;
    font-weight: 600;
    padding: 2px 7px;
    border-radius: 4px;
  }

  .coverage-badge.full {
    background-color: var(--success-bg);
    color: var(--success);
  }

  .coverage-badge.partial {
    background-color: var(--warning-bg);
    color: var(--warning);
  }

  .coverage-badge.none {
    background-color: var(--danger-bg);
    color: var(--danger);
  }

  .provider-endpoint {
    font-size: 12px;
    color: var(--text-muted);
    font-family: monospace;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .service-badges {
    display: flex;
    align-items: center;
    gap: 6px;
    margin-top: 4px;
    flex-wrap: wrap;
  }

  .s-badge {
    font-size: 10px;
    font-weight: 600;
    padding: 2px 6px;
    border-radius: 4px;
    background-color: var(--bg-surface);
    color: var(--text-muted);
  }

  .s-badge.ok {
    background-color: var(--success-bg);
    color: var(--success);
  }

  .s-badge.fail {
    background-color: var(--danger-bg);
    color: var(--danger);
  }

  .s-badge.pending {
    background-color: var(--primary-glow);
    color: var(--primary);
  }

  .provider-meta {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-shrink: 0;
    flex-wrap: wrap;
  }

  .badge-probing {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 12px;
    color: var(--primary);
    background-color: var(--primary-glow);
    padding: 4px 8px;
    border-radius: 6px;
  }

  .latency-badge {
    font-size: 12px;
    font-weight: 600;
    padding: 5px 9px;
    border-radius: 6px;
    background-color: var(--bg-surface);
    color: var(--text-secondary);
  }

  .latency-badge.fast {
    background-color: var(--success-bg);
    color: var(--success);
  }

  .latency-badge.med {
    background-color: var(--warning-bg);
    color: var(--warning);
  }

  .latency-badge.warn {
    background-color: rgba(245, 158, 11, 0.15);
    color: var(--warning);
    border: 1px solid rgba(245, 158, 11, 0.3);
  }

  .latency-badge.bad {
    background-color: var(--danger-bg);
    color: var(--danger);
  }

  .btn-apply-all {
    background-color: var(--bg-surface);
    border: 1px solid var(--border);
    color: var(--text-primary);
    padding: 6px 12px;
    font-size: 12px;
  }
  .btn-apply-all:hover {
    border-color: var(--primary);
    background-color: var(--primary-glow);
    color: var(--primary);
  }

  .btn-icon {
    color: var(--text-secondary);
    padding: 6px;
    border-radius: 6px;
    background-color: var(--bg-surface);
  }
  .btn-icon:hover { color: var(--primary); background-color: var(--bg-surface-hover); }

  .btn-del {
    color: var(--text-muted);
    padding: 6px;
    border-radius: 6px;
    background-color: var(--bg-surface);
  }
  .btn-del:hover { color: var(--danger); background-color: var(--bg-surface-hover); }

  /* Settings Form */
  .settings-form {
    display: flex;
    flex-direction: column;
    gap: 16px;
  }

  .setting-card {
    background-color: var(--bg-card);
    border: 1px solid var(--border);
    border-radius: 10px;
    padding: 16px 20px;
  }

  .setting-row-card {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
  }

  .setting-desc {
    display: flex;
    flex-direction: column;
    gap: 4px;
    margin-bottom: 12px;
  }

  .setting-title {
    font-size: 14px;
    font-weight: 600;
    color: var(--text-primary);
  }

  .setting-sub {
    font-size: 12px;
    color: var(--text-muted);
    line-height: 1.5;
  }

  .add-grid {
    display: grid;
    grid-template-columns: 1fr 1.5fr 1fr auto;
    gap: 10px;
  }

  /* Form inside modal */
  .form-group {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .form-label {
    font-size: 12px;
    color: var(--text-secondary);
  }

  .form-row {
    display: flex;
    gap: 12px;
    align-items: center;
  }

  .form-group.half {
    flex: 1;
  }

  .checkbox-group {
    display: flex;
    align-items: flex-start;
    padding-top: 18px;
  }

  @media (max-width: 760px) {
    .add-grid {
      grid-template-columns: 1fr;
    }
    .status-hero {
      flex-direction: column;
      align-items: flex-start;
    }
    .proxy-banner {
      flex-wrap: wrap;
    }
    .proxy-actions {
      width: 100%;
      justify-content: center;
    }
    .service-card {
      flex-direction: column;
      align-items: stretch;
    }
    .service-selector {
      min-width: 0;
      max-width: none;
      width: 100%;
    }
  }

  .warn-pill {
    background: rgba(245, 158, 11, 0.22);
    color: #fbbf24;
  }

  .hosts-hint-banner {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 10px 14px;
    border-radius: 10px;
    background: rgba(59, 130, 246, 0.08);
    border: 1px solid rgba(59, 130, 246, 0.22);
    font-size: 12.5px;
    color: var(--text-secondary);
    line-height: 1.5;
  }

  .vpn-note-bar {
    padding: 10px 14px;
    border-radius: 10px;
    background: rgba(59, 130, 246, 0.08);
    border: 1px solid rgba(59, 130, 246, 0.22);
    font-size: 12.5px;
    color: var(--text-secondary);
    line-height: 1.5;
  }

  .vpn-note-bar p {
    margin: 0;
  }

  .proxy-card-shell {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  .proxy-card-shell .proxy-banner {
    margin: 0;
  }

  .has-tip {
    cursor: help;
  }

  .muted-inline {
    font-size: 12px;
    color: var(--text-muted);
  }

  .proxy-input-wrap {
    position: relative;
    flex: 1;
    display: flex;
    align-items: center;
    min-width: 180px;
  }

  .proxy-input-wrap .proxy-upstream-input {
    width: 100%;
    padding-right: 32px;
  }

  .btn-help-icon {
    position: absolute;
    right: 6px;
    width: 22px;
    height: 22px;
    border-radius: 999px;
    border: 1px solid var(--border);
    background: rgba(255, 255, 255, 0.06);
    color: var(--text-secondary);
    font-size: 12px;
    font-weight: 700;
    cursor: pointer;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    line-height: 1;
  }

  .btn-help-icon:hover,
  .btn-help-icon.active {
    background: rgba(59, 130, 246, 0.22);
    border-color: rgba(59, 130, 246, 0.55);
    color: #93c5fd;
  }

  .port-field {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 0 8px;
    height: 34px;
    border-radius: 8px;
    border: 1px solid var(--border);
    background: rgba(255, 255, 255, 0.03);
    font-size: 12px;
    color: var(--text-muted);
  }

  .port-input {
    width: 56px;
    border: none;
    background: transparent;
    color: var(--text-primary);
    font-size: 12.5px;
    font-family: inherit;
    outline: none;
    -moz-appearance: textfield;
  }

  .port-input::-webkit-inner-spin-button,
  .port-input::-webkit-outer-spin-button {
    -webkit-appearance: none;
    margin: 0;
  }

  .port-input:disabled {
    opacity: 0.6;
  }

  .btn-copy-compact {
    font-size: 11px;
    padding: 4px 8px;
  }

  .proxy-format-popover {
    background: var(--bg-card);
    border: 1px solid rgba(59, 130, 246, 0.35);
    border-radius: 10px;
    padding: 12px 14px;
    font-size: 12px;
    color: var(--text-secondary);
    user-select: text;
    -webkit-user-select: text;
  }

  .popover-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    margin-bottom: 8px;
    color: var(--text-primary);
  }

  .popover-grid {
    display: flex;
    flex-direction: column;
    gap: 6px;
    line-height: 1.5;
  }

  .fmt-label {
    color: var(--text-muted);
  }

  .link-inline {
    background: none;
    border: none;
    padding: 0;
    color: #60a5fa;
    cursor: pointer;
    font: inherit;
    text-decoration: underline;
  }

  .proxy-view {
    display: flex;
    flex-direction: column;
    gap: 16px;
  }

  .btn-upstream-test {
    padding: 8px 12px;
    border-radius: 8px;
    border: 1px solid var(--border);
    background: rgba(16, 185, 129, 0.14);
    color: #34d399;
    font-size: 12px;
    font-weight: 600;
    cursor: pointer;
    white-space: nowrap;
  }

  .btn-upstream-test:disabled {
    opacity: 0.6;
    cursor: not-allowed;
  }

  .section-card {
    background: var(--bg-card);
    border: 1px solid var(--border);
    border-radius: 12px;
    padding: 16px;
    display: flex;
    flex-direction: column;
    gap: 12px;
  }

  .section-header-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
  }

  .section-header-row h3 {
    margin: 0;
    font-size: 14px;
    font-weight: 600;
  }

  .muted-text {
    margin: 2px 0 0;
    font-size: 12px;
    color: var(--text-muted);
  }

  .proxy-probe-grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(175px, 1fr));
    gap: 10px;
  }

  .probe-chip {
    padding: 10px 12px;
    border-radius: 8px;
    border: 1px solid var(--border);
    background: rgba(255, 255, 255, 0.02);
    font-size: 12px;
  }

  .probe-chip.ok {
    border-color: rgba(16, 185, 129, 0.35);
  }

  .probe-chip.fail {
    border-color: rgba(239, 68, 68, 0.35);
  }

  .probe-chip-top {
    display: flex;
    justify-content: space-between;
    align-items: center;
    margin-bottom: 4px;
    text-transform: capitalize;
  }

  .probe-chip-reason {
    font-size: 11px;
    color: var(--text-muted);
  }

  .apps-list,
  .diag-list {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  .app-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 10px 12px;
    border-radius: 8px;
    border: 1px solid var(--border);
    background: rgba(255, 255, 255, 0.02);
  }

  .app-row-system {
    border-color: rgba(59, 130, 246, 0.35);
    background: rgba(59, 130, 246, 0.06);
  }

  .app-title-line {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
  }

  .app-path {
    font-size: 11px;
    color: var(--text-muted);
    word-break: break-all;
    margin-top: 2px;
  }

  .app-controls {
    display: flex;
    align-items: center;
    gap: 10px;
    flex-shrink: 0;
  }

  .btn-app-launch {
    width: 30px;
    height: 30px;
    border-radius: 999px;
    border: 1.5px solid var(--border);
    background: rgba(255, 255, 255, 0.04);
    color: var(--text-secondary);
    cursor: pointer;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    transition: all 0.16s ease;
  }

  .btn-app-launch:hover:not(:disabled) {
    border-color: #60a5fa;
    color: #93c5fd;
    background: rgba(59, 130, 246, 0.12);
  }

  .btn-app-launch:disabled {
    opacity: 0.4;
    cursor: not-allowed;
  }

  .proxy-switch {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    cursor: pointer;
    user-select: none;
  }

  .proxy-switch.disabled {
    opacity: 0.45;
    cursor: default;
  }

  .proxy-switch input {
    position: absolute;
    opacity: 0;
    width: 0;
    height: 0;
  }

  .proxy-switch-track {
    position: relative;
    width: 38px;
    height: 22px;
    border-radius: 999px;
    background-color: var(--bg-card);
    border: 1px solid var(--border);
    transition: background-color 0.2s, border-color 0.2s;
  }

  .proxy-switch-thumb {
    position: absolute;
    top: 2px;
    left: 2px;
    width: 16px;
    height: 16px;
    border-radius: 50%;
    background-color: var(--text-muted);
    transition: transform 0.2s, background-color 0.2s;
  }

  .proxy-switch input:checked + .proxy-switch-track {
    background-color: var(--success-bg);
    border-color: var(--success);
  }

  .proxy-switch input:checked + .proxy-switch-track .proxy-switch-thumb {
    transform: translateX(16px);
    background-color: var(--success);
  }

  .proxy-switch-label {
    font-size: 11px;
    font-weight: 600;
    color: var(--text-muted);
    min-width: 24px;
  }

  .proxy-switch input:checked ~ .proxy-switch-label {
    color: var(--success);
  }

  .proxy-switch-danger input:checked + .proxy-switch-track {
    background-color: rgba(239, 68, 68, 0.18);
    border-color: #ef4444;
  }

  .proxy-switch-danger input:checked + .proxy-switch-track .proxy-switch-thumb {
    background-color: #ef4444;
  }

  .proxy-switch-danger input:checked ~ .proxy-switch-label {
    color: #ef4444;
  }

  .badge {
    font-size: 11px;
    padding: 2px 7px;
    border-radius: 999px;
    font-weight: 600;
  }

  .badge-ok {
    background: rgba(16, 185, 129, 0.16);
    color: #34d399;
  }

  .badge-muted {
    background: rgba(148, 163, 184, 0.15);
    color: var(--text-muted);
  }

  .badge-warn {
    background: rgba(245, 158, 11, 0.18);
    color: #fbbf24;
  }

  .btn-sm {
    padding: 6px 10px;
    font-size: 12px;
    border-radius: 7px;
    cursor: pointer;
    border: 1px solid var(--border);
  }

  .btn-primary {
    background: #3b82f6;
    color: #fff;
    border-color: #3b82f6;
  }

  .btn-secondary {
    background: rgba(255, 255, 255, 0.06);
    color: var(--text-primary);
  }

  .btn-danger {
    background: rgba(239, 68, 68, 0.2);
    color: #f87171;
    border-color: rgba(239, 68, 68, 0.4);
  }

  .diag-ok {
    font-size: 12.5px;
    color: #34d399;
    padding: 8px 10px;
    border-radius: 8px;
    background: rgba(16, 185, 129, 0.08);
  }

  .diag-item {
    padding: 10px 12px;
    border-radius: 8px;
    border: 1px solid rgba(245, 158, 11, 0.32);
    background: rgba(245, 158, 11, 0.07);
    font-size: 12.5px;
  }

  .diag-item p {
    margin: 4px 0 0;
    color: var(--text-secondary);
  }

  .strategy-select {
    background: var(--bg-surface);
    color: var(--text-primary);
    border: 1px solid var(--border-color);
    border-radius: 8px;
    padding: 6px 8px;
    font-size: 12.5px;
    outline: none;
  }

  .proxy-events-list {
    display: flex;
    flex-direction: column;
    gap: 6px;
    max-height: 220px;
    overflow-y: auto;
    margin-top: 8px;
  }

  .proxy-event-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
    font-size: 12px;
    padding: 6px 8px;
    border-radius: 6px;
    background: rgba(255, 255, 255, 0.03);
    border: 1px solid var(--border-color);
  }

  .ev-action {
    font-weight: 600;
    color: var(--accent-color, #60a5fa);
  }

  .ev-host {
    color: var(--text-primary);
  }

  .ev-detail {
    color: var(--text-secondary);
  }

  .modal-wide {
    max-width: 580px;
    width: 92vw;
  }

  .modal-head-actions {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .pool-add-row {
    display: flex;
    gap: 8px;
    margin: 10px 0 12px;
  }

  .pool-add-row input {
    flex: 1;
  }

  .pool-table {
    width: 100%;
    border-collapse: collapse;
    font-size: 12.5px;
  }

  .pool-table th,
  .pool-table td {
    padding: 6px 8px;
    border-bottom: 1px solid var(--border-color);
    text-align: left;
  }

  .pool-idx {
    width: 32px;
    color: var(--text-secondary);
  }

  .pool-addr {
    word-break: break-all;
  }

  .pool-actions {
    display: flex;
    gap: 4px;
    justify-content: flex-end;
  }

  .proxy-right-controls {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
  }

  .proxy-summary-btn {
    flex: 1;
    min-width: 0;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 8px 12px;
    border-radius: 8px;
    border: 1px solid var(--border-color);
    background: var(--bg-surface);
    color: var(--text-primary);
    cursor: pointer;
    text-align: left;
    overflow: hidden;
  }

  .proxy-summary-btn:hover {
    border-color: var(--primary);
  }

  .summary-primary {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 12.5px;
  }

  .mode-switcher {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 8px;
    padding: 4px;
    border-radius: 10px;
    background: var(--bg-card);
    border: 1px solid var(--border-color);
    margin-bottom: 14px;
  }

  .mode-btn {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 8px;
    padding: 8px 12px;
    border-radius: 7px;
    border: 1px solid transparent;
    background: transparent;
    color: var(--text-secondary);
    cursor: pointer;
    transition: all 0.15s ease;
  }

  .mode-btn.active {
    background: var(--bg-surface);
    color: var(--text-primary);
    border-color: var(--border-color);
  }

  .mode-title {
    font-size: 13px;
    font-weight: 600;
  }

  .mode-sub {
    font-size: 11.5px;
    opacity: 0.75;
  }

  .modal-xl {
    max-width: 820px;
    width: 94vw;
    max-height: 86vh;
  }

  .modal-scroll-body {
    overflow-y: auto;
    max-height: 74vh;
  }

  .side-sheet .modal-scroll-body {
    flex: 1;
    min-height: 0;
    max-height: none;
    padding: 14px 18px 20px;
    gap: 10px;
    overscroll-behavior: contain;
  }

  .side-sheet .servers-view {
    height: auto;
    overflow: visible;
  }

  .routes-filter-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    flex-wrap: wrap;
  }

  .proxy-upstream {
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 10px;
    margin-top: 10px;
  }

  .proxy-right-controls {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
  }

  .proxy-summary-btn {
    flex: 0 1 auto;
    max-width: 340px;
    min-width: 0;
    display: inline-flex;
    align-items: center;
    gap: 8px;
    padding: 7px 12px;
    border-radius: 999px;
    border: 1px solid var(--border-subtle);
    background: var(--bg-surface);
    color: var(--text-primary);
    cursor: pointer;
    text-align: left;
    overflow: hidden;
  }

  .appearance-controls,
  .backup-actions {
    display: flex;
    align-items: center;
    gap: 10px;
    flex-wrap: wrap;
  }

  .accent-dots {
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .accent-dot {
    width: 18px;
    height: 18px;
    border-radius: 50%;
    border: 2px solid transparent;
    cursor: pointer;
    padding: 0;
    transition: transform 0.12s ease;
  }

  .accent-dot:hover {
    transform: scale(1.12);
  }

  .accent-dot.active {
    border-color: var(--text-primary);
  }

  .tunnels-head {
    font-size: 12.5px;
    font-weight: 600;
    color: var(--text-secondary);
    margin-bottom: 6px;
  }

  .tunnels-list {
    max-height: 130px;
  }

  /* FlClash-inspired Material You surfaces, sliding switcher & side-sheet */
  .status-hero,
  .service-card,
  .proxy-card-shell,
  .setting-card,
  .section-card,
  .hosts-hint-banner {
    border-radius: var(--radius-card, 18px);
    border-color: var(--border-subtle);
  }

  .mode-switcher {
    position: relative;
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 0;
    padding: 4px;
    border-radius: 999px;
    background: var(--bg-card);
    border: 1px solid var(--border-subtle);
    margin-bottom: 14px;
    overflow: hidden;
  }

  .mode-thumb {
    position: absolute;
    top: 4px;
    left: 4px;
    bottom: 4px;
    width: calc(50% - 4px);
    border-radius: 999px;
    background: var(--primary);
    box-shadow: 0 4px 14px var(--primary-glow);
    transition: transform 0.26s cubic-bezier(0.22, 1, 0.36, 1);
    pointer-events: none;
  }

  .mode-thumb.is-proxy {
    transform: translateX(100%);
  }

  .mode-switcher .mode-btn {
    position: relative;
    z-index: 1;
    border: none;
    background: transparent;
    border-radius: 999px;
    padding: 8px 14px;
  }

  .mode-switcher .mode-btn.active {
    background: transparent;
    border-color: transparent;
    color: #ffffff;
  }

  .icon-pill-btn {
    border-radius: 999px;
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }

  .proxy-icon-actions {
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .icon-circle-btn {
    width: 34px;
    height: 34px;
    border-radius: 50%;
    border: 1px solid var(--border-subtle);
    background: var(--bg-surface);
    color: var(--text-secondary);
    display: inline-flex;
    align-items: center;
    justify-content: center;
    cursor: pointer;
    font-size: 13px;
    font-weight: 600;
    transition: all 0.15s ease;
  }

  .icon-circle-btn:hover {
    background: var(--bg-surface-hover);
    color: var(--text-primary);
  }

  .icon-circle-btn.accent {
    background: var(--primary);
    color: #ffffff;
    border-color: transparent;
  }

  .icon-circle-btn.active {
    border-color: var(--primary);
    color: var(--primary);
  }

  .icon-circle-btn.spin svg {
    animation: spinPulse 0.9s linear infinite;
  }

  @keyframes spinPulse {
    from { transform: rotate(0deg); }
    to { transform: rotate(360deg); }
  }

  .grouped-list {
    background: var(--bg-card);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-card, 18px);
    overflow: hidden;
  }

  .grouped-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
    padding: 14px 18px;
  }

  .grouped-row + .grouped-row {
    border-top: 1px solid var(--border-subtle);
  }

  .grouped-row .setting-desc {
    margin-bottom: 0;
  }

  .service-icon-box {
    position: relative;
    width: 34px;
    height: 34px;
    border-radius: 10px;
    background: var(--bg-surface);
    color: var(--text-primary);
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex-shrink: 0;
  }

  .service-icon-box :global(svg) {
    width: 17px;
    height: 17px;
    display: block;
  }

  .service-status-dot {
    position: absolute;
    right: -2px;
    bottom: -2px;
    width: 9px;
    height: 9px;
    border-radius: 50%;
    background: var(--text-muted);
    border: 2px solid var(--bg-card);
  }

  .service-status-dot.ok {
    background: var(--success);
  }

  .service-status-dot.err {
    background: var(--danger);
  }

  .sheet-backdrop {
    position: fixed;
    inset: 0;
    background: rgba(0, 0, 0, 0.45);
    backdrop-filter: blur(4px);
    display: flex;
    justify-content: flex-end;
    z-index: 1000;
  }

  .side-sheet {
    width: min(460px, 92vw);
    height: 100vh;
    background: var(--bg-card);
    border-left: 1px solid var(--border-subtle);
    border-radius: 20px 0 0 20px;
    display: flex;
    flex-direction: column;
    box-shadow: -12px 0 32px rgba(0, 0, 0, 0.35);
  }

  .proxy-banner-stack {
    flex-direction: column;
    align-items: stretch;
    gap: 12px;
  }

  .proxy-banner-top,
  .proxy-banner-bottom {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    flex-wrap: wrap;
  }

  .gateway-addr-fields {
    display: flex;
    align-items: center;
    gap: 10px;
    flex-wrap: wrap;
  }

  .host-input {
    width: 100%;
    min-width: 0;
    border: none;
    background: transparent;
    padding: 3px 0;
    line-height: 1.45;
    font-size: 13px;
    text-align: left;
    font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
    box-shadow: none;
  }

  .port-input {
    line-height: 1.45;
    padding: 3px 0;
  }

  .host-input:focus,
  .port-input:focus {
    outline: none;
    box-shadow: none;
    border-color: transparent;
  }

  .port-field:focus-within {
    border-color: var(--border-focus);
    box-shadow: 0 0 0 2px var(--primary-glow);
  }

  .port-field.field-invalid {
    border-color: var(--danger);
  }

  .ip-mode-badge {
    border: 1px solid var(--border);
    background: var(--bg-card);
    color: var(--text-secondary);
    border-radius: 6px;
    padding: 2px 6px;
    font-size: 10.5px;
    font-weight: 700;
    cursor: pointer;
    flex-shrink: 0;
  }

  .ip-mode-badge:hover {
    border-color: var(--primary);
    color: var(--primary);
  }

  .pool-host-mode-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }

  .custom-select-wrap {
    position: relative;
  }

  .custom-select-trigger {
    width: 100%;
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 8px 12px;
    border-radius: 10px;
    border: 1px solid var(--border);
    background: var(--bg-surface);
    color: var(--text-primary);
    font-size: 13px;
    cursor: pointer;
    transition: border-color 0.15s ease;
  }

  .custom-select-trigger:hover {
    border-color: var(--border-focus);
  }

  .custom-select-menu {
    position: absolute;
    top: calc(100% + 6px);
    left: 0;
    right: 0;
    z-index: 50;
    background: var(--bg-surface);
    border: 1px solid var(--border);
    border-radius: 14px;
    padding: 4px;
    box-shadow: 0 12px 28px rgba(0, 0, 0, 0.35);
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .custom-select-option {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 8px 10px;
    border: none;
    border-radius: 10px;
    background: transparent;
    color: var(--text-primary);
    font-size: 13px;
    text-align: left;
    cursor: pointer;
  }

  .custom-select-option:hover,
  .custom-select-option.selected {
    background: var(--bg-surface-hover);
  }

  .custom-select-option.selected {
    color: var(--primary);
    font-weight: 600;
  }

  .gateway-grid .proxy-banner-top {
    min-height: 34px;
  }

  .gateway-grid {
    display: grid;
    grid-template-columns: 1.35fr 1fr;
    gap: 12px;
  }

  .gateway-grid .proxy-banner {
    background: var(--bg-card);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-card, 18px);
    padding: 14px 16px;
  }

  .pool-dash-trigger {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    width: 100%;
    padding: 8px 12px;
    border-radius: 10px;
    border: 1px solid var(--border-subtle);
    background: var(--bg-surface);
    color: var(--text-primary);
    cursor: pointer;
    font-size: 12.5px;
    transition: border-color 0.15s ease, background 0.15s ease;
  }

  .pool-dash-trigger:hover {
    border-color: var(--primary);
    background: var(--bg-surface-hover);
  }

  .pool-dash-value {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--text-secondary);
  }

  @media (max-width: 680px) {
    .gateway-grid {
      grid-template-columns: 1fr;
    }
  }

  .pool-format-help {
    background: var(--bg-surface);
    border: 1px solid var(--border-subtle);
    border-radius: 10px;
    padding: 10px 12px;
    font-size: 12px;
    display: flex;
    flex-direction: column;
    gap: 5px;
    margin-bottom: 12px;
  }

  .side-sheet-wide {
    width: min(760px, 95vw);
  }

  @keyframes slideInRight {
    from { transform: translateX(28px); opacity: 0; }
    to { transform: translateX(0); opacity: 1; }
  }

  .s-badge-icon {
    display: inline-flex;
    align-items: center;
    gap: 5px;
  }

  .mini-svc-icon {
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }

  .mini-svc-icon :global(svg) {
    width: 12px;
    height: 12px;
    display: block;
  }

  .pool-cards-list {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .pool-row-card {
    background: var(--bg-surface);
    border: 1px solid var(--border-subtle);
    border-radius: 12px;
    padding: 10px 12px;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .pool-row-top {
    display: flex;
    align-items: center;
    gap: 10px;
  }

  .pool-row-top .pool-addr {
    flex: 1;
    min-width: 0;
  }

  .icon-only-btn {
    padding: 4px 7px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }

  .gateway-card-flex {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 14px;
  }

  .gateway-left-col {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  .field-grow {
    flex: 1.4;
    min-width: 110px;
  }

  .field-grow .host-input {
    width: 100%;
    min-width: 0;
  }

  .field-port-grow {
    flex: 1;
    min-width: 90px;
  }

  .field-port-grow .port-input {
    width: 100%;
    min-width: 0;
  }

  .gateway-power-circle {
    width: 50px;
    height: 50px;
    border-radius: 50%;
    border: none;
    background: var(--primary);
    color: #ffffff;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex-shrink: 0;
    cursor: pointer;
    box-shadow: 0 6px 18px var(--primary-glow);
    transition: transform 0.15s ease, background-color 0.2s ease, box-shadow 0.2s ease;
  }

  .gateway-power-circle:hover {
    transform: scale(1.06);
  }

  .gateway-power-circle.running {
    background: var(--danger);
    box-shadow: 0 6px 18px rgba(239, 68, 68, 0.28);
  }

  .pool-mode-tabs {
    display: flex;
    align-items: center;
    justify-content: space-between;
    margin: 0;
  }

  .pool-add-row {
    display: flex;
    gap: 8px;
    margin: 0;
  }

  .pool-fields-box {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .pool-fields-row1 {
    display: grid;
    grid-template-columns: 102px minmax(0, 1fr) 78px;
    gap: 8px;
  }

  .pool-fields-row2 {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) auto;
    gap: 8px;
  }

  .pool-fields-row1 input,
  .pool-fields-row1 select,
  .pool-fields-row2 input {
    min-width: 0;
    width: 100%;
  }

  .app-footer {
    flex-shrink: 0;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 8px 20px;
    background-color: var(--bg-surface);
    border-top: 1px solid var(--border);
  }

  .footer-badges {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
    min-width: 0;
  }

  .footer-controls {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-shrink: 0;
  }

  .live-mode-pill {
    font-size: 11px;
    font-weight: 500;
    padding: 3px 8px;
    border-radius: 999px;
    background: var(--bg-app);
    border: 1px solid var(--border);
    color: var(--text-secondary);
    white-space: nowrap;
  }

  .btn-icon-sm {
    width: 26px;
    height: 26px;
    border-radius: 7px;
    border: 1px solid var(--border);
    background: var(--bg-app);
    color: var(--text-secondary);
    display: inline-flex;
    align-items: center;
    justify-content: center;
    cursor: pointer;
    transition: background-color 0.15s ease, color 0.15s ease;
  }

  .btn-icon-sm:hover:not(:disabled) {
    background: var(--bg-surface-hover, var(--bg-app));
    color: var(--text-primary);
    border-color: var(--border-hover, var(--border));
  }

  .btn-icon-sm:disabled {
    opacity: 0.6;
    cursor: default;
  }

  :global(.spin) {
    animation: spin-rotate 0.9s linear infinite;
  }

  @keyframes spin-rotate {
    from { transform: rotate(0deg); }
    to { transform: rotate(360deg); }
  }
</style>
