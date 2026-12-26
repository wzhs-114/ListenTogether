export namespace config {
	
	export class AppConfig {
	    serverIp: string;
	    serverPort: string;
	    baseUrl: string;
	    adminPassword: string;
	    authorName: string;
	    backWords: string;
	    neteaseCookie: string;
	    neteaseQuality: string;
	    neteaseEnabled: boolean;
	    neteaseApiPort: string;
	    biliCookie: string;
	    bilibiliEnabled: boolean;
	    queueMaxSize: number;
	    queueHistorySize: number;
	    queueMaxUserSongs: number;
	    maxPlaylistImportSize: number;
	    chatMaxHistorySize: number;
	    chatMinIntervalMs: number;
	    chatMaxMessageLength: number;
	    cacheMaxSize: string;
	    authRateLimitEnabled: boolean;
	    authMaxAttempts: number;
	    authWindowSeconds: number;
	    authBlockDuration: number;
	    autoStart: boolean;
	    openOnStart: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AppConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.serverIp = source["serverIp"];
	        this.serverPort = source["serverPort"];
	        this.baseUrl = source["baseUrl"];
	        this.adminPassword = source["adminPassword"];
	        this.authorName = source["authorName"];
	        this.backWords = source["backWords"];
	        this.neteaseCookie = source["neteaseCookie"];
	        this.neteaseQuality = source["neteaseQuality"];
	        this.neteaseEnabled = source["neteaseEnabled"];
	        this.neteaseApiPort = source["neteaseApiPort"];
	        this.biliCookie = source["biliCookie"];
	        this.bilibiliEnabled = source["bilibiliEnabled"];
	        this.queueMaxSize = source["queueMaxSize"];
	        this.queueHistorySize = source["queueHistorySize"];
	        this.queueMaxUserSongs = source["queueMaxUserSongs"];
	        this.maxPlaylistImportSize = source["maxPlaylistImportSize"];
	        this.chatMaxHistorySize = source["chatMaxHistorySize"];
	        this.chatMinIntervalMs = source["chatMinIntervalMs"];
	        this.chatMaxMessageLength = source["chatMaxMessageLength"];
	        this.cacheMaxSize = source["cacheMaxSize"];
	        this.authRateLimitEnabled = source["authRateLimitEnabled"];
	        this.authMaxAttempts = source["authMaxAttempts"];
	        this.authWindowSeconds = source["authWindowSeconds"];
	        this.authBlockDuration = source["authBlockDuration"];
	        this.autoStart = source["autoStart"];
	        this.openOnStart = source["openOnStart"];
	    }
	}

}

export namespace login {
	
	export class Account {
	    loggedIn: boolean;
	    nickname: string;
	    userId: number;
	
	    static createFrom(source: any = {}) {
	        return new Account(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.loggedIn = source["loggedIn"];
	        this.nickname = source["nickname"];
	        this.userId = source["userId"];
	    }
	}
	export class Check {
	    code: number;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new Check(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.message = source["message"];
	    }
	}
	export class QR {
	    key: string;
	    image: string;
	
	    static createFrom(source: any = {}) {
	        return new QR(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.image = source["image"];
	    }
	}

}

export namespace main {
	
	export class BilibiliLoginState {
	    phase: string;
	    message: string;
	    configured: boolean;
	    restartRequired: boolean;
	
	    static createFrom(source: any = {}) {
	        return new BilibiliLoginState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.phase = source["phase"];
	        this.message = source["message"];
	        this.configured = source["configured"];
	        this.restartRequired = source["restartRequired"];
	    }
	}
	export class VaultImportResult {
	    configImported: boolean;
	    cancelled: boolean;
	    summary: string;
	    restartRequired: boolean;
	
	    static createFrom(source: any = {}) {
	        return new VaultImportResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.configImported = source["configImported"];
	        this.cancelled = source["cancelled"];
	        this.summary = source["summary"];
	        this.restartRequired = source["restartRequired"];
	    }
	}
	export class VaultStatus {
	    shared: boolean;
	    vaultDir: string;
	    autoImportedFrom: string;
	    hasPersonalAccount: boolean;
	    preferredNickname: string;
	    credentialWarning: string;
	
	    static createFrom(source: any = {}) {
	        return new VaultStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.shared = source["shared"];
	        this.vaultDir = source["vaultDir"];
	        this.autoImportedFrom = source["autoImportedFrom"];
	        this.hasPersonalAccount = source["hasPersonalAccount"];
	        this.preferredNickname = source["preferredNickname"];
	        this.credentialWarning = source["credentialWarning"];
	    }
	}

}

export namespace tunnel {
	
	export class Check {
	    id: string;
	    ms: number;
	    issue: string;

	    static createFrom(source: any = {}) {
	        return new Check(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.ms = source["ms"];
	        this.issue = source["issue"];
	    }
	}
	export class NetworkReport {
	    checks: Check[];

	    static createFrom(source: any = {}) {
	        return new NetworkReport(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.checks = this.convertValues(source["checks"], Check);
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
	export class State {
	    proxy: boolean;
	    stage: string;
	    phase: string;
	    url: string;
	    message: string;
	    running: boolean;
	
	    static createFrom(source: any = {}) {
	        return new State(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.proxy = source["proxy"];
	        this.stage = source["stage"];
	        this.phase = source["phase"];
	        this.url = source["url"];
	        this.message = source["message"];
	        this.running = source["running"];
	    }
	}

}

export namespace updates {

	export class Result {
	    version: string;
	    status: string;

	    static createFrom(source: any = {}) {
	        return new Result(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.status = source["status"];
	    }
	}

}

