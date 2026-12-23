export namespace intake {
	
	export class Manual {
	    issuer: string;
	    account: string;
	    secret: string;
	    type: string;
	    algorithm: string;
	    digits: number;
	    period: number;
	    counter: number;
	
	    static createFrom(source: any = {}) {
	        return new Manual(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.issuer = source["issuer"];
	        this.account = source["account"];
	        this.secret = source["secret"];
	        this.type = source["type"];
	        this.algorithm = source["algorithm"];
	        this.digits = source["digits"];
	        this.period = source["period"];
	        this.counter = source["counter"];
	    }
	}
	export class Preview {
	    key: string;
	    issuer: string;
	    account: string;
	    type: string;
	    duplicate: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Preview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.issuer = source["issuer"];
	        this.account = source["account"];
	        this.type = source["type"];
	        this.duplicate = source["duplicate"];
	    }
	}
	export class Result {
	    found: boolean;
	    accounts: Preview[];
	    skipped: number;
	    batchGot: number;
	    batchSize: number;
	
	    static createFrom(source: any = {}) {
	        return new Result(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.found = source["found"];
	        this.accounts = this.convertValues(source["accounts"], Preview);
	        this.skipped = source["skipped"];
	        this.batchGot = source["batchGot"];
	        this.batchSize = source["batchSize"];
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
	
	export class Account {
	    id: string;
	    type: string;
	    issuer: string;
	    account: string;
	    icon: string;
	    tags: string[];
	    favorite: boolean;
	    digits: number;
	    period: number;
	    algorithm: string;
	    createdAt: number;
	    deletedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new Account(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.type = source["type"];
	        this.issuer = source["issuer"];
	        this.account = source["account"];
	        this.icon = source["icon"];
	        this.tags = source["tags"];
	        this.favorite = source["favorite"];
	        this.digits = source["digits"];
	        this.period = source["period"];
	        this.algorithm = source["algorithm"];
	        this.createdAt = source["createdAt"];
	        this.deletedAt = source["deletedAt"];
	    }
	}
	export class Code {
	    code: string;
	    validUntil: number;
	
	    static createFrom(source: any = {}) {
	        return new Code(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.validUntil = source["validUntil"];
	    }
	}
	export class Connection {
	    email: string;
	    hasData: boolean;
	    password: boolean;
	    resumed: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Connection(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.email = source["email"];
	        this.hasData = source["hasData"];
	        this.password = source["password"];
	        this.resumed = source["resumed"];
	    }
	}
	export class Overview {
	    accounts: Account[];
	    lastBackupAt: number;
	    needsBackup: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Overview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.accounts = this.convertValues(source["accounts"], Account);
	        this.lastBackupAt = source["lastBackupAt"];
	        this.needsBackup = source["needsBackup"];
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
	export class Prefs {
	    theme: string;
	    hotkey: string;
	    keepInTray: boolean;
	    hideAfterCopy: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Prefs(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.theme = source["theme"];
	        this.hotkey = source["hotkey"];
	        this.keepInTray = source["keepInTray"];
	        this.hideAfterCopy = source["hideAfterCopy"];
	    }
	}
	export class Secret {
	    key: string;
	    qr: string;
	
	    static createFrom(source: any = {}) {
	        return new Secret(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.qr = source["qr"];
	    }
	}
	export class State {
	    phase: string;
	    hasPrevious: boolean;
	    version: string;
	    dataDir: string;
	    minPassword: number;
	
	    static createFrom(source: any = {}) {
	        return new State(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.phase = source["phase"];
	        this.hasPrevious = source["hasPrevious"];
	        this.version = source["version"];
	        this.dataDir = source["dataDir"];
	        this.minPassword = source["minPassword"];
	    }
	}
	export class SyncStatus {
	    available: boolean;
	    on: boolean;
	    needsSignIn: boolean;
	    attention: boolean;
	    running: boolean;
	    email: string;
	    device: string;
	    lastAt: number;
	    error: string;
	    devices: vault.SyncDevice[];
	    damaged: number;
	    newer: number;
	
	    static createFrom(source: any = {}) {
	        return new SyncStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.available = source["available"];
	        this.on = source["on"];
	        this.needsSignIn = source["needsSignIn"];
	        this.attention = source["attention"];
	        this.running = source["running"];
	        this.email = source["email"];
	        this.device = source["device"];
	        this.lastAt = source["lastAt"];
	        this.error = source["error"];
	        this.devices = this.convertValues(source["devices"], vault.SyncDevice);
	        this.damaged = source["damaged"];
	        this.newer = source["newer"];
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

export namespace strength {
	
	export class Strength {
	    score: number;
	    ok: boolean;
	    hint: string;
	
	    static createFrom(source: any = {}) {
	        return new Strength(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.score = source["score"];
	        this.ok = source["ok"];
	        this.hint = source["hint"];
	    }
	}

}

export namespace vault {
	
	export class Details {
	    issuer: string;
	    account: string;
	    icon: string;
	    tags: string[];
	    notes: string;
	
	    static createFrom(source: any = {}) {
	        return new Details(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.issuer = source["issuer"];
	        this.account = source["account"];
	        this.icon = source["icon"];
	        this.tags = source["tags"];
	        this.notes = source["notes"];
	    }
	}
	export class ImportResult {
	    added: number;
	    existing: number;
	
	    static createFrom(source: any = {}) {
	        return new ImportResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.added = source["added"];
	        this.existing = source["existing"];
	    }
	}
	export class Settings {
	    autoLockMinutes: number;
	    lockOnSuspend: boolean;
	    clipboardClearSeconds: number;
	    hideCodes: boolean;
	    blockScreenCapture: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Settings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.autoLockMinutes = source["autoLockMinutes"];
	        this.lockOnSuspend = source["lockOnSuspend"];
	        this.clipboardClearSeconds = source["clipboardClearSeconds"];
	        this.hideCodes = source["hideCodes"];
	        this.blockScreenCapture = source["blockScreenCapture"];
	    }
	}
	export class SyncDevice {
	    id: string;
	    name: string;
	    savedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new SyncDevice(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.savedAt = source["savedAt"];
	    }
	}

}

