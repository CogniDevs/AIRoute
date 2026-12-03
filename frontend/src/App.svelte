<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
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
    message: 'Инициализация...',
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
  let localProxyPort: number = 2080;
  let showProxyFormatHelp = false;
  let proxyCardEl: HTMLElement | null = null;
  let isSavingUpstream = false;
  let isTestingProxy = false;
  let proxyProbeResults: domain.ProbeResult[] = [];
  let conflicts: diagnostics.ConflictReport | null = null;
  let isCheckingConflicts = false;
  let aiApps: apps.AppStatus[] = [];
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
  let isTogglingProxy: boolean = false;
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
    matrix: Record<string, domain.ProbeResult>
  ): string {
    const prov = provs.find(p => p.id === provId);
    if (prov) {
      if (!prov.enabled) return `${prov.name} (отключен)`;
      const probe = matrix[`${prov.id}:${srvId}`];
      if (probe && !probe.is_clean) {
        return `${prov.name} — недоступен (${probe.reason || 'ошибка'})`;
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
        reason: firstReason || (workingCount > 0 ? 'Рабочий' : 'Не проверен')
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
        showNotice('Сканирование отменено', 3000);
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
      showNotice(next ? 'Автозапуск включён (свёрнуто в трей)' : 'Автозапуск отключён', 3000);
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
      showNotice('Подбор маршрутов отменён', 3000);
      return;
    }
    const failedKeys = Object.keys(st.failed_targets || {});
    if (failedKeys.length > 0) {
      const failedNames = failedKeys.map(id => getServiceName(id)).join(', ');
      if (st.patched_count === 0) {
        errorMessage = `Нет подходящих DNS для: ${failedNames}`;
      } else {
        showNotice(`Маршруты обновлены (${st.patched_count}). Нет подходящих DNS для: ${failedNames}`, 5000);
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
        errorMessage = 'Включите хотя бы один сервис для маршрутизации';
        return;
      }
      status = await ApplyAutoBest(enabled);
      syncTargetProvidersFromStatus(status);
      reportApplyOutcome(status, 'Лучшие шлюзы подобраны и записаны в hosts');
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
      reportApplyOutcome(status, 'Маршруты успешно обновлены в hosts');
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
      showNotice('Файл hosts успешно очищен от правил AIRoute', 4000);
    } catch (err: any) {
      errorMessage = String(err);
    } finally {
      isApplying = false;
    }
  }

  async function handleTestAll() {
    if (selectedServerTargets.length === 0) {
      errorMessage = 'Выберите хотя бы один сервис для замера пинга';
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
        errorMessage = 'Включите хотя бы один сервис на вкладке «Маршруты»';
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
        showNotice('Применение отменено', 3000);
        return;
      }
      const failedKeys = Object.keys(status.failed_targets || {});
      if (failedKeys.length > 0) {
        const failedNames = failedKeys.map(id => getServiceName(id)).join(', ');
        if (failedKeys.length >= enabled.length) {
          errorMessage = `На "${provName}" нет подходящих DNS ни для одного из выбранных сервисов`;
        } else {
          showNotice(`"${provName}" применён (${status.patched_count}). Нет подходящих DNS для: ${failedNames}`, 5000);
        }
      } else {
        showNotice(`Все выбранные сервисы переключены на "${provName}"`, 4000);
      }
    } catch (err: any) {
      errorMessage = String(err);
    } finally {
      isApplying = false;
      isCancelling = false;
    }
  }

  async function handleToggleProxy() {
    const port = Number(localProxyPort);
    if (!Number.isInteger(port) || port < 1 || port > 65535) {
      errorMessage = 'Укажите корректный порт локального шлюза (1–65535)';
      return;
    }
    isTogglingProxy = true;
    errorMessage = '';
    try {
      const next = !status.proxy_running;
      status = await ToggleProxy(next, port);
    } catch (err: any) {
      errorMessage = String(err);
    } finally {
      isTogglingProxy = false;
    }
  }

  async function handleSaveUpstreamProxy() {
    isSavingUpstream = true;
    errorMessage = '';
    try {
      status = await SetUpstreamProxy(upstreamProxyInput.trim());
      upstreamProxyInput = status.upstream_proxy || '';
      if (upstreamProxyInput) {
        showNotice('Внешний upstream-прокси сохранён', 3000);
      } else {
        showNotice('Внешний upstream-прокси отключён', 3000);
      }
    } catch (err: any) {
      errorMessage = String(err);
    } finally {
      isSavingUpstream = false;
    }
  }

  function copyProxyEnv() {
    const addr = status.proxy_addr || `127.0.0.1:${localProxyPort || 2080}`;
    navigator.clipboard.writeText(`http://${addr}`);
    showNotice(`Адрес прокси http://${addr} скопирован в буфер`, 3000);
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
      aiApps = await ListAIApps();
    } catch (err: any) {
      errorMessage = String(err);
    }
  }

  async function handleTestUpstreamProxy() {
    isTestingProxy = true;
    errorMessage = '';
    try {
      const target = upstreamProxyInput.trim() || status.upstream_proxy || '';
      const enabled = getEnabledTargets();
      proxyProbeResults = await TestUpstreamProxy(target, enabled);
      showNotice('Проверка прокси по AI-сервисам завершена', 3000);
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
      aiApps = await ConfigureAIAppProxy(appItem.id, !appItem.proxyEnabled);
      showNotice(
        !appItem.proxyEnabled
          ? `${appItem.name}: прокси AIRoute включён`
          : `${appItem.name}: прокси AIRoute отключён`,
        3000
      );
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
          ? `${appItem.name}: kill-switch включён`
          : `${appItem.name}: kill-switch отключён`,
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
      errorMessage = 'Укажите название и адрес сервера';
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
      showNotice(`Сервер "${updated.name}" сохранен`, 3000);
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
    if (!confirm('Сбросить все серверы к стандартным заводским настройкам?')) return;
    try {
      await ResetDefaultProviders();
      await loadProviders();
      showNotice('Серверы сброшены к значениям по умолчанию', 3000);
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
      showNotice(`Синхронизировано ${count} серверов из онлайн-каталога`, 4000);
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
      showNotice(`Адрес "${textToCopy}" скопирован в буфер`, 3000);
    }
  }

  async function handleAddCustom() {
    if (!newName.trim() || !newEndpoint.trim()) {
      errorMessage = 'Введите название и адрес сервера';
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
      showNotice(`Сервер "${p.name}" добавлен`, 3000);
    } catch (err: any) {
      errorMessage = String(err);
    }
  }

  async function handleRemove(id: string) {
    try {
      await RemoveCustomProvider(id);
      probeResults = probeResults.filter(r => r.provider_id !== id);
      await loadProviders();
      showNotice('Сервер удален', 3000);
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
        <span>Smart Hosts</span>
      </button>

      <button class="nav-item" class:active={activeTab === 'proxy'} on:click={() => activeTab = 'proxy'}>
        <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2">
          <path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"></path>
        </svg>
        <span>Прокси-щит</span>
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
        <span>DNS-серверы</span>
        <span class="count-pill">{providers.length}</span>
      </button>

      <button class="nav-item" class:active={activeTab === 'settings'} on:click={() => activeTab = 'settings'}>
        <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2">
          <circle cx="12" cy="12" r="3"></circle>
          <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 0 1 0 2.83 2 2 0 0 1-2.83 0l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-2 2 2 2 0 0 1-2-2v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 0 1-2.83 0 2 2 0 0 1 0-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1-2-2 2 2 0 0 1 2-2h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 0 1 0-2.83 2 2 0 0 1 2.83 0l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 2-2 2 2 0 0 1 2 2v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 0 1 2.83 0 2 2 0 0 1 0 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 2 2 2 2 0 0 1-2 2h-.09a1.65 1.65 0 0 0-1.51 1z"></path>
        </svg>
        <span>Настройки</span>
      </button>
    </nav>
  </header>

  <!-- Notifications -->
  {#if errorMessage}
    <div class="notification-bar error">
      <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2">
        <circle cx="12" cy="12" r="10"></circle>
        <line x1="12" y1="8" x2="12" y2="12"></line>
        <line x1="12" y1="16" x2="12.01" y2="16"></line>
      </svg>
      <span>{errorMessage}</span>
      <button class="icon-close" on:click={() => errorMessage = ''} aria-label="Закрыть">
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
      <button class="icon-close" on:click={() => showNotice('')} aria-label="Закрыть">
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
                  Пропатчено {status.patched_count} из {status.total_count} сервисов
                {:else}
                  Правила не применены — стандартный DNS
                {/if}
              </span>
            </div>
            {#if isScanning || isApplying}
              <div class="hero-subline hero-progress-text" title={probeProgress.current_name || ''}>
                {#if probeProgress.total > 0}
                  Проверка шлюзов: {probeProgress.done} / {probeProgress.total}{#if probeProgress.current_name} — {probeProgress.current_name}{/if}
                {:else}
                  Подбор и применение маршрутов...
                {/if}
              </div>
            {:else}
              <div class="hero-subline hero-path" title={status.hosts_path}>
                <span>hosts:</span> {status.hosts_path || 'Определяется...'}
              </div>
            {/if}
          </div>

          <div class="hero-actions">
            <button class="btn-action primary" disabled={isApplying || isScanning} on:click={handleAutoBest}>
              {#if isApplying}
                <span class="mini-spinner"></span>
                <span>Применение...</span>
              {:else}
                <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2">
                  <polygon points="13 2 3 14 12 14 11 22 21 10 12 10 13 2"></polygon>
                </svg>
                <span>Подобрать лучшие и применить</span>
              {/if}
            </button>

            <button class="btn-action secondary" disabled={isApplying || isScanning} on:click={handleApplyManual}>
              <span>Применить</span>
            </button>

            {#if isScanning || isApplying}
              <button class="btn-action danger" disabled={isCancelling} on:click={handleCancelProbe}>
                <span>{isCancelling ? 'Отмена...' : 'Отменить'}</span>
              </button>
            {/if}

            {#if status.patched_count > 0}
              <button class="btn-action danger" disabled={isApplying || isScanning} on:click={handleClearHosts}>
                <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2">
                  <polyline points="3 6 5 6 21 6"></polyline>
                  <path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6m3 0V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"></path>
                </svg>
                <span>Откатить hosts</span>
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
            <strong>Smart Hosts</strong> меняет только системный файл <code>hosts</code> без фонового процесса.
            Если включён туннельный VPN, он перекроет <code>hosts</code> — используйте вкладку
            <button class="link-inline" on:click={() => activeTab = 'proxy'}>Прокси-щит</button>.
          </div>
          {#if conflicts?.vpnActive}
            <span class="badge badge-warn">Активен VPN-туннель</span>
          {/if}
        </div>

        <!-- Filter toggle for selectors -->
        <div class="routes-filter-row">
          <label class="toggle-label">
            <input type="checkbox" bind:checked={hideBrokenInSelectors} />
            <span>Скрывать заведомо нерабочие шлюзы в списках выбора</span>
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
                      <span class="badge-active">hosts активен</span>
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
                        {status.failed_targets?.[srv.id] || status.routes?.[srv.id]?.error || 'Нет подходящих DNS'}
                      </span>
                    {:else}
                      <span class="route-inactive">Маршрутизация выключена (прямое соединение)</span>
                    {/if}
                  </div>
                </div>
              </div>

              <!-- Provider Selector Dropdown -->
              <div class="service-selector">
                <span class="sel-label">Шлюз:</span>
                <select bind:value={targetProvider[srv.id]} disabled={!targetEnabled[srv.id]}>
                  <option value="auto">
                    Авто (лучший: {bestGlobalByService[srv.id]?.provider_name ? `${bestGlobalByService[srv.id]?.provider_name} — ${bestGlobalByService[srv.id]?.latency_ms} ms` : 'будет подобран'})
                  </option>

                  {#if targetProvider[srv.id] && targetProvider[srv.id] !== 'auto' && !isProviderInMainOptions(targetProvider[srv.id], srv.id, providers, probeMatrix, hideBrokenInSelectors)}
                    <option value={targetProvider[srv.id]}>
                      {getFallbackProviderLabel(targetProvider[srv.id], srv.id, providers, status, probeMatrix)}
                    </option>
                  {/if}

                  <optgroup label="Рабочие серверы">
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
                    <optgroup label="Недоступные для этого сервиса">
                      {#each providers as prov}
                        {#if prov.enabled && probeMatrix[`${prov.id}:${srv.id}`] && !probeMatrix[`${prov.id}:${srv.id}`].is_clean}
                          <option value={prov.id} disabled={targetProvider[srv.id] !== prov.id}>
                            {prov.name} — недоступен ({probeMatrix[`${prov.id}:${srv.id}`].reason || 'ошибка'})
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
                <span class="proxy-title">Внешний прокси</span>
                <span
                  class="tag-noroot has-tip"
                  title="При сбое или отсутствии внешнего прокси локальный шлюз возвращает ошибку (502) и никогда не пускает трафик напрямую с вашим реальным IP."
                >Fail-Closed</span>
                <span class="muted-inline">
                  {status.proxy_running ? `Шлюз активен: ${status.proxy_addr}` : 'Локальный шлюз выключен'}
                </span>
              </div>

              <div class="proxy-upstream">
                <div class="proxy-input-wrap">
                  <input
                    type="text"
                    class="proxy-upstream-input"
                    bind:value={upstreamProxyInput}
                    placeholder="Введите адрес прокси"
                    aria-label="Внешний upstream-прокси"
                  />
                  <button
                    type="button"
                    class="btn-help-icon"
                    class:active={showProxyFormatHelp}
                    title="Поддерживаемые форматы прокси"
                    aria-label="Поддерживаемые форматы прокси"
                    on:click|stopPropagation={() => showProxyFormatHelp = !showProxyFormatHelp}
                  >?</button>
                </div>

                <label class="port-field" title="Локальный порт шлюза AIRoute на 127.0.0.1">
                  <span>Порт</span>
                  <input
                    type="number"
                    min="1"
                    max="65535"
                    class="port-input"
                    bind:value={localProxyPort}
                    disabled={status.proxy_running}
                    aria-label="Порт локального шлюза"
                  />
                </label>

                <button
                  class="btn-upstream-save"
                  disabled={isSavingUpstream}
                  on:click={handleSaveUpstreamProxy}
                >
                  {isSavingUpstream ? 'Сохранение...' : 'Применить'}
                </button>
                <button
                  class="btn-upstream-test"
                  disabled={isTestingProxy}
                  on:click={handleTestUpstreamProxy}
                  title="Проверить доступность и задержку каждого AI-сервиса через указанный прокси"
                >
                  {isTestingProxy ? 'Проверка...' : 'Проверить'}
                </button>
              </div>
            </div>

            <div class="proxy-actions">
              <button
                class="btn-vpn-power"
                class:active={status.proxy_running}
                disabled={isTogglingProxy}
                on:click={handleToggleProxy}
                title={status.proxy_running ? 'Остановить локальный шлюз' : 'Запустить локальный шлюз'}
                aria-label={status.proxy_running ? 'Остановить локальный шлюз' : 'Запустить локальный шлюз'}
              >
                {#if isTogglingProxy}
                  <span class="mini-spinner"></span>
                {:else}
                  <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
                    <path d="M18.36 6.64a9 9 0 1 1-12.73 0"></path>
                    <line x1="12" y1="2" x2="12" y2="12"></line>
                  </svg>
                {/if}
              </button>

              {#if status.proxy_running}
                <button class="btn-copy btn-copy-compact" on:click={copyProxyEnv} title="Скопировать адрес локального шлюза">
                  <span>{status.proxy_addr || `127.0.0.1:${localProxyPort}`}</span>
                  <svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2">
                    <rect x="9" y="9" width="13" height="13" rx="2" ry="2"></rect>
                    <path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"></path>
                  </svg>
                </button>
              {/if}
            </div>
          </div>

          {#if showProxyFormatHelp}
            <div class="proxy-format-popover" role="region" aria-label="Форматы ввода прокси">
              <div class="popover-head">
                <strong>Поддерживаемые форматы прокси (текст можно выделить и скопировать)</strong>
                <button type="button" class="icon-close" on:click={() => showProxyFormatHelp = false} aria-label="Закрыть подсказку">
                  <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2">
                    <line x1="18" y1="6" x2="6" y2="18"></line>
                    <line x1="6" y1="6" x2="18" y2="18"></line>
                  </svg>
                </button>
              </div>
              <div class="popover-grid">
                <div><span class="fmt-label">SOCKS5H (DNS через прокси, рекомендуется):</span> <code>socks5h://user:pass@host:1080</code></div>
                <div><span class="fmt-label">SOCKS5 / HTTP / HTTPS:</span> <code>socks5://user:pass@host:1080</code>, <code>http://user:pass@host:8080</code>, <code>https://host:443</code></div>
                <div><span class="fmt-label">Короткий формат:</span> <code>ip:port:user:pass</code> или <code>user:pass@ip:port</code></div>
                <div><span class="fmt-label">Режим Fail-Closed:</span> при обрыве внешнего прокси трафик блокируется (502) и не уходит напрямую с реальным IP.</div>
              </div>
            </div>
          {/if}
        </div>

        <div class="vpn-note-bar">
          <p>
            Если на ПК включён системный VPN на весь трафик, добавьте <code>AIRoute</code> (или IP вашего внешнего прокси) в исключения (Split Tunneling) VPN-клиента, чтобы избежать двойного туннеля.
          </p>
        </div>

        {#if proxyProbeResults.length > 0}
          <div class="section-card">
            <div class="section-header-row">
              <h3>Проверка прокси по AI-сервисам</h3>
              <span class="muted-text">{proxyProbeResults[0].provider_name}</span>
            </div>
            <div class="proxy-probe-grid">
              {#each proxyProbeResults as res}
                <div class="probe-chip" class:ok={res.is_clean} class:fail={!res.is_clean}>
                  <div class="probe-chip-top">
                    <strong>{res.target}</strong>
                    <span>{res.is_clean ? `${res.latency_ms} мс` : 'Ошибка'}</span>
                  </div>
                  <div class="probe-chip-reason">{res.reason}</div>
                </div>
              {/each}
            </div>
          </div>
        {/if}

        <!-- AI Agents Integration -->
        <div class="section-card">
          <div class="section-header-row">
            <div>
              <h3>AI-агенты и IDE</h3>
              <p class="muted-text">Направляет трафик выбранных клиентов через локальный шлюз <code>127.0.0.1:2080</code> без глобального системного прокси.</p>
            </div>
            <button class="btn-secondary btn-sm" on:click={refreshAIApps}>Обновить</button>
          </div>

          <div class="apps-list">
            {#each aiApps as appItem}
              <div class="app-row">
                <div class="app-meta">
                  <div class="app-title-line">
                    <strong>{appItem.name}</strong>
                    {#if appItem.installed}
                      <span class="badge badge-ok">Установлен</span>
                    {:else}
                      <span class="badge badge-muted">Не найден</span>
                    {/if}
                    <span class="muted-text">{appItem.method}</span>
                  </div>
                  {#if appItem.installPath}
                    <div class="app-path">{appItem.installPath}</div>
                  {/if}
                  {#if appItem.note}
                    <div class="muted-text">{appItem.note}</div>
                  {/if}
                </div>

                <div class="app-controls">
                  {#if appItem.id !== 'claude-desktop'}
                    <button
                      class="btn-sm"
                      class:btn-primary={!appItem.proxyEnabled}
                      class:btn-secondary={appItem.proxyEnabled}
                      disabled={!appItem.installed || busyAppId === appItem.id}
                      on:click={() => handleToggleAppProxy(appItem)}
                    >
                      {appItem.proxyEnabled ? 'Отключить прокси' : 'Подключить прокси'}
                    </button>
                  {/if}
                  <button
                    class="btn-sm"
                    class:btn-danger={appItem.killSwitchActive}
                    class:btn-secondary={!appItem.killSwitchActive}
                    disabled={!appItem.installed || busyAppId === appItem.id}
                    title="Блокирует в брандмауэре Windows прямой выход приложения в сеть (IPv4 и IPv6), разрешая только локальный шлюз AIRoute."
                    on:click={() => handleToggleAppKillSwitch(appItem)}
                  >
                    {appItem.killSwitchActive ? 'Kill-Switch: ВКЛ' : 'Kill-Switch'}
                  </button>
                </div>
              </div>
            {/each}
          </div>
        </div>

        <!-- Conflict Diagnostics -->
        <div class="section-card">
          <div class="section-header-row">
            <div>
              <h3>Диагностика конфликтов</h3>
              <p class="muted-text">Проверка активных VPN-туннелей, сторонних переменных прокси и посторонних записей в hosts.</p>
            </div>
            <button class="btn-secondary btn-sm" disabled={isCheckingConflicts} on:click={refreshConflicts}>
              {isCheckingConflicts ? 'Проверка...' : 'Проверить'}
            </button>
          </div>

          {#if !conflicts || !conflicts.hasConflicts}
            <div class="diag-ok">Конфликтов окружения не обнаружено.</div>
          {:else}
            <div class="diag-list">
              {#each conflicts.items as item}
                <div class="diag-item">
                  <strong>{item.title}</strong>
                  <p>{item.detail}</p>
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
            <h2>Доступные DNS-шлюзы</h2>
            <p>Ранжирование по покрытию выбранных сервисов и среднему пингу</p>
          </div>
          <div class="toolbar-controls">
            <label class="toggle-label">
              <input type="checkbox" bind:checked={hideBrokenServers} />
              <span>Скрыть нерабочие{#if hiddenServersCount > 0} ({hiddenServersCount}){/if}</span>
            </label>
            <button class="btn-action secondary" disabled={isSyncingCatalog || isScanning} on:click={handleSyncCatalog} title="Обновить пул серверов из онлайн-каталога dns.quic.best">
              {#if isSyncingCatalog}
                <span class="mini-spinner"></span>
                <span>Обновление...</span>
              {:else}
                <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2">
                  <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"></path>
                  <polyline points="7 10 12 15 17 10"></polyline>
                  <line x1="12" y1="15" x2="12" y2="3"></line>
                </svg>
                <span>Обновить из сети</span>
              {/if}
            </button>
            <button
              class="btn-primary"
              disabled={isScanning || isApplying || selectedServerTargets.length === 0}
              on:click={handleTestAll}
              title={selectedServerTargets.length === 0 ? 'Выберите хотя бы один сервис для замера' : 'Замерить пинг по выбранным сервисам'}
            >
              <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" class:rotating={isScanning}>
                <polyline points="23 4 23 10 17 10"></polyline>
                <polyline points="1 20 1 14 7 14"></polyline>
                <path d="M3.51 9a9 9 0 0 1 14.85-3.36L23 10M1 14l4.64 4.36A9 9 0 0 0 20.49 15"></path>
              </svg>
              <span>{isScanning ? 'Замер пинга...' : 'Замерить пинг всех'}</span>
            </button>
            {#if isScanning}
              <button class="btn-action danger" disabled={isCancelling} on:click={handleCancelProbe}>
                <span>{isCancelling ? 'Отмена...' : 'Отменить'}</span>
              </button>
            {/if}
          </div>
        </div>

        <!-- Target Filter Chips -->
        <div class="target-filter-bar">
          <span class="filter-bar-label">Сервисы для теста:</span>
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
                title="Выбрать все сервисы"
              >
                Все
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
                  Инициализация замера...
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
              <label class="custom-checkbox provider-enable-cb" title={prov.enabled ? 'Отключить сервер' : 'Включить сервер'}>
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
                    <span class="tag-custom">Свой</span>
                  {/if}
                  {#if !prov.enabled}
                    <span class="tag-disabled">Отключен</span>
                  {/if}

                  <!-- Coverage Badge -->
                  {#if activeServerServices.length > 0 && serverStats[prov.id] && serverStats[prov.id].tested}
                    <span
                      class="coverage-badge"
                      class:full={serverStats[prov.id].workingCount === activeServerServices.length}
                      class:partial={serverStats[prov.id].workingCount > 0 && serverStats[prov.id].workingCount < activeServerServices.length}
                      class:none={serverStats[prov.id].workingCount === 0}
                    >
                      {serverStats[prov.id].workingCount}/{activeServerServices.length} сервисов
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
                        title={`${s.name}: ${probeMatrix[`${prov.id}:${s.id}`]?.reason || (probingProviders.has(prov.id) ? 'Замер...' : 'Не проверен')}`}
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
                    <span>Пинг...</span>
                  </div>
                {:else if serverStats[prov.id] && serverStats[prov.id].workingCount > 0}
                  <div class="latency-container" title={`Средний пинг рабочих сервисов: ${serverStats[prov.id].avgLat} ms (мин: ${serverStats[prov.id].minLat} ms)`}>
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
                    Недоступен
                  </span>
                {/if}

                <button
                  class="btn-apply-all"
                  disabled={isApplying || isScanning || !prov.enabled}
                  on:click={() => handleApplyProviderToAll(prov.id)}
                  title="Назначить этот сервер для всех активных сервисов и записать hosts"
                >
                  <svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2">
                    <polyline points="20 6 9 17 4 12"></polyline>
                  </svg>
                  <span>Применить ко всем</span>
                </button>

                <!-- Copy Endpoint Button -->
                <button class="btn-icon" on:click={() => copyProviderEndpoint(prov)} title="Скопировать DoH / IP адрес сервера">
                  <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2">
                    <rect x="9" y="9" width="13" height="13" rx="2" ry="2"></rect>
                    <path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"></path>
                  </svg>
                </button>

                <!-- Edit Server Button -->
                <button class="btn-icon" on:click={() => openEditModal(prov)} title="Редактировать сервер">
                  <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2">
                    <path d="M11 4H4a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7"></path>
                    <path d="M18.5 2.5a2.121 2.121 0 0 1 3 3L12 15l-4 1 1-4 9.5-9.5z"></path>
                  </svg>
                </button>

                <!-- Delete Server Button (available for any provider) -->
                <button class="btn-del" disabled={isScanning || isApplying} on:click={() => handleRemove(prov.id)} title="Удалить сервер">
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
            <h2>Настройки и свои серверы</h2>
            <p>Управление пользовательскими резолверами и системными параметрами</p>
          </div>
          <div class="toolbar-controls">
            <button class="btn-action secondary" disabled={isSyncingCatalog || isScanning} on:click={handleSyncCatalog}>
              <span>Синхронизировать с онлайн-каталогом</span>
            </button>
            <button class="btn-action danger" disabled={isScanning || isApplying} on:click={handleResetProviders}>
              <span>Сбросить к заводским</span>
            </button>
          </div>
        </div>

        <div class="settings-form">
          <!-- Autostart & Tray Section -->
          <div class="setting-card setting-row-card">
            <div class="setting-desc" style="margin-bottom: 0;">
              <span class="setting-title">Автозапуск с системой</span>
              <span class="setting-sub">Запускать AIRoute при входе в систему в свёрнутом виде (<code>--minimized</code>)</span>
            </div>
            <label class="custom-checkbox" title={autostartEnabled ? 'Отключить автозапуск' : 'Включить автозапуск'}>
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
              <span class="setting-title">Добавить свой DNS шлюз</span>
              <span class="setting-sub">Поддержка пользовательских DoH (HTTPS) или IP резолверов</span>
            </div>

            <div class="add-grid">
              <input type="text" placeholder="Название (напр. Мой Zapret DoH)" bind:value={newName} />
              <input type="text" placeholder="Адрес (https://.../dns-query или IP)" bind:value={newEndpoint} />
              <input type="text" placeholder="IP шлюза (опционально)" bind:value={newIP} />
              <button class="btn-primary" on:click={handleAddCustom}>
                <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2">
                  <line x1="12" y1="5" x2="12" y2="19"></line>
                  <line x1="5" y1="12" x2="19" y2="12"></line>
                </svg>
                <span>Добавить</span>
              </button>
            </div>
          </div>

          <!-- Architecture Info -->
          <div class="setting-card info-card">
            <div class="setting-desc">
              <span class="setting-title">О модели работы AIRoute</span>
              <span class="setting-sub">
                В отличие от традиционных VPN, AIRoute работает по принципу <b>Smart Hosts Patcher</b>.
                При нажатии «Применить» приложение находит чистые шлюзы и вносит точечные записи в системный файл <code>hosts</code>.
                После этого приложение не тратит оперативную память и не нагружает процессор (Zero-RAM), а трафик идёт напрямую на максимальной скорости интернет-провайдера.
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
          <span class="modal-title">Редактирование сервера</span>
          <button class="icon-close" on:click={closeEditModal} aria-label="Закрыть">
            <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2">
              <line x1="18" y1="6" x2="6" y2="18"></line>
              <line x1="6" y1="6" x2="18" y2="18"></line>
            </svg>
          </button>
        </div>

        <div class="modal-body">
          <div class="form-group">
            <label class="form-label" for="edit-name">Название сервера:</label>
            <input id="edit-name" type="text" bind:value={editName} placeholder="Название сервера" />
          </div>

          <div class="form-group">
            <label class="form-label" for="edit-ep">DoH / DNS эндпоинт:</label>
            <input id="edit-ep" type="text" bind:value={editEndpoint} placeholder="https://domain.tld/dns-query" />
          </div>

          <div class="form-group">
            <label class="form-label" for="edit-gw">Шлюзы / Прямые IP (через запятую):</label>
            <input id="edit-gw" type="text" bind:value={editGateways} placeholder="5.129.221.64, 5.129.221.79" />
          </div>

          <div class="form-row">
            <div class="form-group half">
              <label class="form-label" for="edit-kind">Протокол:</label>
              <select id="edit-kind" bind:value={editKind}>
                <option value="doh">DoH (DNS over HTTPS)</option>
                <option value="udp">UDP Standard DNS</option>
              </select>
            </div>

            <div class="form-group half checkbox-group">
              <label class="custom-checkbox">
                <input type="checkbox" bind:checked={editEnabled} />
                <span class="checkmark"></span>
                <span class="cb-label">Сервер включен</span>
              </label>
            </div>
          </div>
        </div>

        <div class="modal-footer">
          <button class="btn-action secondary" on:click={closeEditModal}>Отмена</button>
          <button class="btn-action primary" on:click={handleSaveEditedProvider}>Сохранить</button>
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
    display: flex;
    justify-content: center;
    align-items: center;
    padding: 12px 24px;
    background-color: var(--bg-surface);
    border-bottom: 1px solid var(--border);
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

  .btn-upstream-save {
    background-color: var(--bg-card);
    border: 1px solid var(--border);
    border-radius: 6px;
    padding: 6px 12px;
    color: var(--text-primary);
    font-size: 12px;
    cursor: pointer;
    white-space: nowrap;
  }

  .btn-upstream-save:hover:not(:disabled) {
    border-color: var(--primary);
  }

  .btn-upstream-save:disabled {
    opacity: 0.6;
    cursor: default;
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

  .btn-vpn-power {
    width: 52px;
    height: 52px;
    border-radius: 999px;
    border: 2px solid var(--border);
    background: rgba(255, 255, 255, 0.04);
    color: var(--text-secondary);
    cursor: pointer;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    transition: all 0.18s ease;
  }

  .btn-vpn-power:hover:not(:disabled) {
    border-color: #60a5fa;
    color: #93c5fd;
    background: rgba(59, 130, 246, 0.12);
  }

  .btn-vpn-power.active {
    border-color: #10b981;
    color: #34d399;
    background: rgba(16, 185, 129, 0.16);
    box-shadow: 0 0 14px rgba(16, 185, 129, 0.25);
  }

  .btn-vpn-power:disabled {
    opacity: 0.6;
    cursor: not-allowed;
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
    gap: 8px;
    flex-shrink: 0;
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
