export namespace main {
	
	export class FFmpegInfo {
	    available: boolean;
	    ffmpegPath: string;
	    ffprobePath: string;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new FFmpegInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.available = source["available"];
	        this.ffmpegPath = source["ffmpegPath"];
	        this.ffprobePath = source["ffprobePath"];
	        this.message = source["message"];
	    }
	}
	export class MoveResult {
	    reviewFolder: string;
	    moved: string[];
	    failed: string[];
	    skipped: string[];
	    manifestPath: string;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new MoveResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.reviewFolder = source["reviewFolder"];
	        this.moved = source["moved"];
	        this.failed = source["failed"];
	        this.skipped = source["skipped"];
	        this.manifestPath = source["manifestPath"];
	        this.message = source["message"];
	    }
	}
	export class SelfTestResult {
	    ok: boolean;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new SelfTestResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.message = source["message"];
	    }
	}
	export class Settings {
	    folder: string;
	    minSim: number;
	    includeVideo: boolean;
	    scanMode: string;
	    eco: boolean;
	    afterAction: string;
	    theme: string;
	    lang: string;
	    cacheDisabled: boolean;
	    referenceDirs: string[];
	
	    static createFrom(source: any = {}) {
	        return new Settings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.folder = source["folder"];
	        this.minSim = source["minSim"];
	        this.includeVideo = source["includeVideo"];
	        this.scanMode = source["scanMode"];
	        this.eco = source["eco"];
	        this.afterAction = source["afterAction"];
	        this.theme = source["theme"];
	        this.lang = source["lang"];
	        this.cacheDisabled = source["cacheDisabled"];
	        this.referenceDirs = source["referenceDirs"];
	    }
	}
	export class UndoResult {
	    restored: number;
	    failed: string[];
	    reviewFolder: string;
	
	    static createFrom(source: any = {}) {
	        return new UndoResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.restored = source["restored"];
	        this.failed = source["failed"];
	        this.reviewFolder = source["reviewFolder"];
	    }
	}

}

