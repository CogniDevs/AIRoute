<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import { lang, setLang, t, translateBackendMessage } from './lib/i18n';
  import {
    GetStatus,
    GetProviders,
    TestProvidersList,
    CancelProbe,
    ApplyAutoBest,
    ApplyRoutes,
    ClearRoutes,
    ToggleProxy,
    SetUpstreamProxy,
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
  import { apps, diagnostics, domain } from '../wailsjs/go/models';

  type Tab = 'routes' | 'proxy' | 'servers' | 'settings';
  let activeTab: Tab = 'routes';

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
  let localProxyPort: number = 18080;
  let showProxyFormatHelp = false;
  let proxyCardEl: HTMLElement | null = null;
  let isTestingProxy = false;
  let proxyProbeResults: domain.ProbeResult[] = [];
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
    await Promise.all([refreshState(), loadProviders(), refreshConflicts(), refreshAIApps()]);

    EventsOn('proxy:status', (st: domain.RouteState) => {
      if (st) {
        status = st;
      }
      refreshAIApps();
    });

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
  });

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
      const target = upstreamProxyInput.trim() || status.upstream_proxy || '';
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
      activeTab = 'servers';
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
        <span>{$t('nav.smartHosts')}</span>
      </button>

      <button class="nav-item" class:active={activeTab === 'proxy'} on:click={() => activeTab = 'proxy'}>
        <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2">
          <path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"></path>
        </svg>
        <span>{$t('nav.proxyShield')}</span>
        {#if conflicts?.hasConflicts}
          <span class="count-pill warn-pill">{conflicts.items.length}</span>
        {/if}
      </button>

      <button class="nav-item" class:active={activeTab === 'servers'} on:click={() => activeTab = 'servers'}>
        <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2">
          <rect x="2" y="2" width="20" height="8" rx="2" ry="2"></rect>
          <rect x="2" y="14" width="20" height="8" rx="2" ry="2"></rect>
          <line x1="6" y1="6" x2="6.01" y2="6"></line>
          <line x1="6" y1="18" x2="6.01" y2="18"></line>
        </svg>
        <span>{$t('nav.dnsGateways')}</span>
        <span class="count-pill">{providers.length}</span>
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
      <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2">
        <circle cx="12" cy="12" r="10"></circle>
        <line x1="12" y1="8" x2="12" y2="12"></line>
        <line x1="12" y1="16" x2="12.01" y2="16"></line>
      </svg>
      <span>{translateBackendMessage(errorMessage, $lang)}</span>
      <button class="icon-close" on:click={() => errorMessage = ''} aria-label={$t('common.close')}>
        <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2">
          <line x1="18" y1="6" x2="6" y2="18"></line>
          <line x1="6" y1="6" x2="18" y2="18"></line>
        </svg>
      </button>
    </div>
  {/if}

  {#if successNotice}
    <div class="notification-bar success">
      <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2">
        <path d="M22 11.08V12a10 10 0 1 1-5.93-9.14"></path>
        <polyline points="22 4 12 14.01 9 11.01"></polyline>
      </svg>
      <span>{successNotice}</span>
      <button class="icon-close" on:click={() => showNotice('')} aria-label={$t('common.close')}>
        <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2">
          <line x1="18" y1="6" x2="6" y2="18"></line>
          <line x1="6" y1="6" x2="18" y2="18"></line>
        </svg>
      </button>
    </div>
  {/if}

  <!-- Main Content -->
  <main class="view-body">
    <!-- 1. ROUTES TAB (Main smart patcher control) -->
    {#if activeTab === 'routes'}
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
            <button class="link-inline" on:click={() => activeTab = 'proxy'}>{$t('routes.hintLink')}</button>.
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
                      {#if status.routes[srv.id].latency_ms > 0}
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
    {:else if activeTab === 'proxy'}
      <div class="proxy-view">
        <!-- Upstream Proxy + Local Gateway -->
        <div class="proxy-card-shell" bind:this={proxyCardEl}>
          <div class="proxy-banner">
            <div class="proxy-info">
              <div class="proxy-header">
                <span class="proxy-title">{$t('proxy.upstreamTitle')}</span>
                <span
                  class="tag-noroot has-tip"
                  title={$t('proxy.failClosedTip')}
                >Fail-Closed</span>
                {#if status.proxy_running}
                  <button class="btn-copy btn-copy-compact" on:click={copyProxyEnv} title={$t('proxy.copyGatewayTip')}>
                    <span>{$t('proxy.gatewayActive', { addr: status.proxy_addr || `127.0.0.1:${localProxyPort}` })}</span>
                    <svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2">
                      <rect x="9" y="9" width="13" height="13" rx="2" ry="2"></rect>
                      <path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"></path>
                    </svg>
                  </button>
                {:else}
                  <span class="muted-inline">{$t('proxy.gatewayStopped')}</span>
                {/if}
              </div>

              <div class="proxy-upstream">
                <div class="proxy-input-wrap">
                  <input
                    type="text"
                    class="proxy-upstream-input"
                    bind:value={upstreamProxyInput}
                    placeholder={$t('proxy.upstreamPlaceholder')}
                    aria-label={$t('proxy.upstreamAriaLabel')}
                  />
                  <button
                    type="button"
                    class="btn-help-icon"
                    class:active={showProxyFormatHelp}
                    title={$t('proxy.formatsTip')}
                    aria-label={$t('proxy.formatsTip')}
                    on:click|stopPropagation={() => showProxyFormatHelp = !showProxyFormatHelp}
                  >?</button>
                </div>

                <label class="port-field" title={$t('proxy.portTip')}>
                  <span>{$t('proxy.portLabel')}</span>
                  <input
                    type="number"
                    min="1"
                    max="65535"
                    class="port-input"
                    bind:value={localProxyPort}
                    disabled={status.proxy_running}
                    aria-label={$t('proxy.portAriaLabel')}
                  />
                </label>

                <button
                  class="btn-upstream-test"
                  disabled={isTestingProxy}
                  on:click={handleTestUpstreamProxy}
                  title={$t('proxy.testTip')}
                >
                  {isTestingProxy ? $t('common.checking') : $t('common.check')}
                </button>
              </div>
            </div>
          </div>

          {#if showProxyFormatHelp}
            <div class="proxy-format-popover" role="region" aria-label={$t('proxy.formatPopoverAria')}>
              <div class="popover-head">
                <strong>{$t('proxy.formatPopoverTitle')}</strong>
                <button type="button" class="icon-close" on:click={() => showProxyFormatHelp = false} aria-label={$t('proxy.closeHelpAria')}>
                  <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2">
                    <line x1="18" y1="6" x2="6" y2="18"></line>
                    <line x1="6" y1="6" x2="18" y2="18"></line>
                  </svg>
                </button>
              </div>
              <div class="popover-grid">
                <div><span class="fmt-label">{$t('proxy.fmtSocks5hLabel')}</span> <code>socks5h://user:pass@host:1080</code></div>
                <div><span class="fmt-label">{$t('proxy.fmtOtherLabel')}</span> <code>socks5://user:pass@host:1080</code>, <code>http://user:pass@host:8080</code>, <code>https://host:443</code></div>
                <div><span class="fmt-label">{$t('proxy.fmtShortLabel')}</span> <code>ip:port:user:pass</code> / <code>user:pass@ip:port</code></div>
                <div><span class="fmt-label">{$t('proxy.fmtFailClosedLabel')}</span> {$t('proxy.fmtFailClosedDesc')}</div>
              </div>
            </div>
          {/if}
        </div>

        <div class="vpn-note-bar">
          <p>
            {$t('proxy.vpnNotePrefix')} <code>AIRoute</code> {$t('proxy.vpnNoteSuffix')}
          </p>
          <p>{$t('proxy.launchHint')}</p>
        </div>

        {#if proxyProbeResults.length > 0}
          <div class="section-card">
            <div class="section-header-row">
              <div>
                <h3>{$t('proxy.probeCardTitle')}</h3>
                <span class="muted-text">
                  {proxyProbeResults[0].provider_name} · OK: {proxyProbeResults.filter((r) => r.is_clean).length}/{proxyProbeResults.length}
                </span>
              </div>
              <button
                class="btn-secondary btn-sm"
                on:click={() => isProxyProbeCollapsed = !isProxyProbeCollapsed}
              >
                {isProxyProbeCollapsed ? $t('proxy.expand') : $t('proxy.collapse')}
              </button>
            </div>
            {#if !isProxyProbeCollapsed}
              <div class="proxy-probe-grid">
                {#each proxyProbeResults as res}
                  <div class="probe-chip" class:ok={res.is_clean} class:fail={!res.is_clean}>
                    <div class="probe-chip-top">
                      <strong>{res.target}</strong>
                      <span>{res.is_clean ? `${res.latency_ms} ${$t('common.ms')}` : $t('common.error')}</span>
                    </div>
                    <div class="probe-chip-reason">{translateBackendMessage(res.reason, $lang)}</div>
                  </div>
                {/each}
              </div>
            {/if}
          </div>
        {/if}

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

    <!-- 2. SERVERS TAB (DNS latency scanner & quick switch) -->
    {:else if activeTab === 'servers'}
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
                        class="s-badge"
                        class:ok={probeMatrix[`${prov.id}:${s.id}`]?.is_clean}
                        class:fail={probeMatrix[`${prov.id}:${s.id}`] && !probeMatrix[`${prov.id}:${s.id}`]?.is_clean}
                        class:pending={probingProviders.has(prov.id)}
                        title={`${s.name}: ${probeMatrix[`${prov.id}:${s.id}`]?.reason ? translateBackendMessage(probeMatrix[`${prov.id}:${s.id}`].reason, $lang) : (probingProviders.has(prov.id) ? $t('servers.probingEllipsis') : $t('common.notTested'))}`}
                      >
                        {s.id.slice(0, 3).toUpperCase()}:
                        {#if probingProviders.has(prov.id)}
                          ...
                        {:else if probeMatrix[`${prov.id}:${s.id}`]?.is_clean}
                          {probeMatrix[`${prov.id}:${s.id}`].latency_ms}ms
                        {:else if probeMatrix[`${prov.id}:${s.id}`]}
                          ×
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

    <!-- 3. SETTINGS TAB (Custom servers & info) -->
    {:else if activeTab === 'settings'}
      <div class="settings-view">
        <div class="view-toolbar">
          <div class="toolbar-info">
            <h2>{$t('settings.title')}</h2>
            <p>{$t('settings.subtitle')}</p>
          </div>
          <div class="toolbar-controls">
            <button class="btn-action secondary" disabled={isSyncingCatalog || isScanning} on:click={handleSyncCatalog}>
              <span>{$t('settings.syncCatalog')}</span>
            </button>
            <button class="btn-action danger" disabled={isScanning || isApplying} on:click={handleResetProviders}>
              <span>{$t('settings.resetDefaults')}</span>
            </button>
          </div>
        </div>

        <div class="settings-form">
          <!-- Language Section -->
          <div class="setting-card setting-row-card">
            <div class="setting-desc" style="margin-bottom: 0;">
              <span class="setting-title">{$t('settings.languageTitle')}</span>
              <span class="setting-sub">{$t('settings.languageSub')}</span>
            </div>
            <div class="lang-switcher lang-switcher-inline" role="group" aria-label={$t('nav.langLabel')}>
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
          </div>

          <!-- Autostart & Tray Section -->
          <div class="setting-card setting-row-card">
            <div class="setting-desc" style="margin-bottom: 0;">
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

  <!-- Edit Provider Modal -->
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
</style>
