export namespace apps {
	
	export class AppStatus {
	    id: string;
	    name: string;
	    installed: boolean;
	    installPath: string;
	    proxyEnabled: boolean;
	    killSwitchActive: boolean;
	    running: boolean;
	    method: string;
	    note?: string;
	
	    static createFrom(source: any = {}) {
	        return new AppStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.installed = source["installed"];
	        this.installPath = source["installPath"];
	        this.proxyEnabled = source["proxyEnabled"];
	        this.killSwitchActive = source["killSwitchActive"];
	        this.running = source["running"];
	        this.method = source["method"];
	        this.note = source["note"];
	    }
	}
	export class SystemProxyStatus {
	    pacActive: boolean;
	    terminalActive: boolean;
	    pacUrl: string;
	
	    static createFrom(source: any = {}) {
	        return new SystemProxyStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.pacActive = source["pacActive"];
	        this.terminalActive = source["terminalActive"];
	        this.pacUrl = source["pacUrl"];
	    }
	}

}

export namespace diagnostics {
	
	export class ConflictItem {
	    code: string;
	    severity: string;
	    title: string;
	    detail: string;
	
	    static createFrom(source: any = {}) {
	        return new ConflictItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.severity = source["severity"];
	        this.title = source["title"];
	        this.detail = source["detail"];
	    }
	}
	export class ConflictReport {
	    hasConflicts: boolean;
	    vpnActive: boolean;
	    items: ConflictItem[];
	
	    static createFrom(source: any = {}) {
	        return new ConflictReport(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.hasConflicts = source["hasConflicts"];
	        this.vpnActive = source["vpnActive"];
	        this.items = this.convertValues(source["items"], ConflictItem);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace domain {
	
	export class ProbeResult {
	    provider_id: string;
	    provider_name: string;
	    ip: string;
	    latency_ms: number;
	    is_clean: boolean;
	    reason: string;
	    target: string;
	
	    static createFrom(source: any = {}) {
	        return new ProbeResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider_id = source["provider_id"];
	        this.provider_name = source["provider_name"];
	        this.ip = source["ip"];
	        this.latency_ms = source["latency_ms"];
	        this.is_clean = source["is_clean"];
	        this.reason = source["reason"];
	        this.target = source["target"];
	    }
	}
	export class Provider {
	    id: string;
	    name: string;
	    kind: string;
	    endpoint: string;
	    fallback_ips?: string[];
	    gateways?: string[];
	    enabled: boolean;
	    is_custom: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Provider(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.kind = source["kind"];
	        this.endpoint = source["endpoint"];
	        this.fallback_ips = source["fallback_ips"];
	        this.gateways = source["gateways"];
	        this.enabled = source["enabled"];
	        this.is_custom = source["is_custom"];
	    }
	}
	export class ServiceRoute {
	    target: string;
	    enabled: boolean;
	    provider_id: string;
	    provider_name: string;
	    ip: string;
	    latency_ms: number;
	    error?: string;
	    upstream_proxy?: string;
	
	    static createFrom(source: any = {}) {
	        return new ServiceRoute(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.target = source["target"];
	        this.enabled = source["enabled"];
	        this.provider_id = source["provider_id"];
	        this.provider_name = source["provider_name"];
	        this.ip = source["ip"];
	        this.latency_ms = source["latency_ms"];
	        this.error = source["error"];
	        this.upstream_proxy = source["upstream_proxy"];
	    }
	}
	export class RouteState {
	    is_enabled: boolean;
	    active_mode: string;
	    active_target: string;
	    active_provider: string;
	    active_ip: string;
	    latency_ms: number;
	    // Go type: time
	    last_updated: any;
	    message: string;
	    routes: Record<string, ServiceRoute>;
	    patched_count: number;
	    total_count: number;
	    hosts_path: string;
	    proxy_running: boolean;
	    proxy_addr: string;
	    upstream_proxy?: string;
	    failed_targets?: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new RouteState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.is_enabled = source["is_enabled"];
	        this.active_mode = source["active_mode"];
	        this.active_target = source["active_target"];
	        this.active_provider = source["active_provider"];
	        this.active_ip = source["active_ip"];
	        this.latency_ms = source["latency_ms"];
	        this.last_updated = this.convertValues(source["last_updated"], null);
	        this.message = source["message"];
	        this.routes = this.convertValues(source["routes"], ServiceRoute, true);
	        this.patched_count = source["patched_count"];
	        this.total_count = source["total_count"];
	        this.hosts_path = source["hosts_path"];
	        this.proxy_running = source["proxy_running"];
	        this.proxy_addr = source["proxy_addr"];
	        this.upstream_proxy = source["upstream_proxy"];
	        this.failed_targets = source["failed_targets"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace main {
	
	export class RouteDiagnostic {
	    target: string;
	    domain: string;
	    expected_ip: string;
	    resolved_ips: string[];
	    matches_hosts: boolean;
	    has_ipv6: boolean;
	    tls_ok: boolean;
	    latency_ms: number;
	    status: string;
	    hint: string;
	
	    static createFrom(source: any = {}) {
	        return new RouteDiagnostic(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.target = source["target"];
	        this.domain = source["domain"];
	        this.expected_ip = source["expected_ip"];
	        this.resolved_ips = source["resolved_ips"];
	        this.matches_hosts = source["matches_hosts"];
	        this.has_ipv6 = source["has_ipv6"];
	        this.tls_ok = source["tls_ok"];
	        this.latency_ms = source["latency_ms"];
	        this.status = source["status"];
	        this.hint = source["hint"];
	    }
	}

}

export namespace proxy {
	
	export class ActiveTunnelInfo {
	    id: number;
	    host: string;
	    route: string;
	    duration_sec: number;
	
	    static createFrom(source: any = {}) {
	        return new ActiveTunnelInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.host = source["host"];
	        this.route = source["route"];
	        this.duration_sec = source["duration_sec"];
	    }
	}
	export class ProxyEvent {
	    time: string;
	    action: string;
	    host?: string;
	    route?: string;
	    detail?: string;
	
	    static createFrom(source: any = {}) {
	        return new ProxyEvent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.time = source["time"];
	        this.action = source["action"];
	        this.host = source["host"];
	        this.route = source["route"];
	        this.detail = source["detail"];
	    }
	}

}

