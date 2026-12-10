export namespace db {
	
	export class CallHistory {
	    id: number;
	    method_id: number;
	    environment_id: number;
	    request_json: string;
	    metadata_json: string;
	    response_json: string;
	    grpc_status: string;
	    error_message: string;
	    elapsed_ms: number;
	    is_batch: boolean;
	    batch_summary: string;
	    // Go type: time
	    created_at: any;
	    project_name?: string;
	    service_name?: string;
	    method_name?: string;
	    environment_name?: string;
	
	    static createFrom(source: any = {}) {
	        return new CallHistory(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.method_id = source["method_id"];
	        this.environment_id = source["environment_id"];
	        this.request_json = source["request_json"];
	        this.metadata_json = source["metadata_json"];
	        this.response_json = source["response_json"];
	        this.grpc_status = source["grpc_status"];
	        this.error_message = source["error_message"];
	        this.elapsed_ms = source["elapsed_ms"];
	        this.is_batch = source["is_batch"];
	        this.batch_summary = source["batch_summary"];
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.project_name = source["project_name"];
	        this.service_name = source["service_name"];
	        this.method_name = source["method_name"];
	        this.environment_name = source["environment_name"];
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
	export class Environment {
	    id: number;
	    name: string;
	    host: string;
	    port: number;
	    tls_enabled: boolean;
	    metadata_json: string;
	    timeout_sec: number;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	
	    static createFrom(source: any = {}) {
	        return new Environment(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.host = source["host"];
	        this.port = source["port"];
	        this.tls_enabled = source["tls_enabled"];
	        this.metadata_json = source["metadata_json"];
	        this.timeout_sec = source["timeout_sec"];
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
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
	export class ProjectEnvConfig {
	    id: number;
	    project_id: number;
	    environment_id: number;
	    port: number;
	    base_path: string;
	
	    static createFrom(source: any = {}) {
	        return new ProjectEnvConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.project_id = source["project_id"];
	        this.environment_id = source["environment_id"];
	        this.port = source["port"];
	        this.base_path = source["base_path"];
	    }
	}
	export class ProjectVersion {
	    id: number;
	    project_id: number;
	    version: string;
	    source_type: string;
	    source_name: string;
	    file_count: number;
	    method_count: number;
	    is_current: boolean;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	
	    static createFrom(source: any = {}) {
	        return new ProjectVersion(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.project_id = source["project_id"];
	        this.version = source["version"];
	        this.source_type = source["source_type"];
	        this.source_name = source["source_name"];
	        this.file_count = source["file_count"];
	        this.method_count = source["method_count"];
	        this.is_current = source["is_current"];
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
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
	export class ProtoProject {
	    id: number;
	    name: string;
	    source_type: string;
	    root_path: string;
	    project_type: string;
	    current_version_id: number;
	    current_version: string;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	
	    static createFrom(source: any = {}) {
	        return new ProtoProject(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.source_type = source["source_type"];
	        this.root_path = source["root_path"];
	        this.project_type = source["project_type"];
	        this.current_version_id = source["current_version_id"];
	        this.current_version = source["current_version"];
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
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
	export class RPCMethod {
	    id: number;
	    project_id: number;
	    package_name: string;
	    service_name: string;
	    method_name: string;
	    request_type: string;
	    response_type: string;
	    client_streaming: boolean;
	    server_streaming: boolean;
	
	    static createFrom(source: any = {}) {
	        return new RPCMethod(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.project_id = source["project_id"];
	        this.package_name = source["package_name"];
	        this.service_name = source["service_name"];
	        this.method_name = source["method_name"];
	        this.request_type = source["request_type"];
	        this.response_type = source["response_type"];
	        this.client_streaming = source["client_streaming"];
	        this.server_streaming = source["server_streaming"];
	    }
	}
	export class RequestExample {
	    id: number;
	    method_id: number;
	    name: string;
	    request_json: string;
	    metadata_json: string;
	    response_example_json: string;
	    batch_result_json: string;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	
	    static createFrom(source: any = {}) {
	        return new RequestExample(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.method_id = source["method_id"];
	        this.name = source["name"];
	        this.request_json = source["request_json"];
	        this.metadata_json = source["metadata_json"];
	        this.response_example_json = source["response_example_json"];
	        this.batch_result_json = source["batch_result_json"];
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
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
	
	export class BatchCallItem {
	    index: number;
	    request_json: string;
	    metadata_json: string;
	    response_json: string;
	    status: string;
	    success: boolean;
	    error_message: string;
	    elapsed_ms: number;
	    started_at: string;
	
	    static createFrom(source: any = {}) {
	        return new BatchCallItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.index = source["index"];
	        this.request_json = source["request_json"];
	        this.metadata_json = source["metadata_json"];
	        this.response_json = source["response_json"];
	        this.status = source["status"];
	        this.success = source["success"];
	        this.error_message = source["error_message"];
	        this.elapsed_ms = source["elapsed_ms"];
	        this.started_at = source["started_at"];
	    }
	}
	export class BatchCallResult {
	    total_requests: number;
	    completed_count: number;
	    success_count: number;
	    failure_count: number;
	    cancelled: boolean;
	    total_elapsed_ms: number;
	    qps: number;
	    min_ms: number;
	    max_ms: number;
	    avg_ms: number;
	    p50_ms: number;
	    p95_ms: number;
	    p99_ms: number;
	    status_counts: Record<string, number>;
	    items: BatchCallItem[];
	
	    static createFrom(source: any = {}) {
	        return new BatchCallResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.total_requests = source["total_requests"];
	        this.completed_count = source["completed_count"];
	        this.success_count = source["success_count"];
	        this.failure_count = source["failure_count"];
	        this.cancelled = source["cancelled"];
	        this.total_elapsed_ms = source["total_elapsed_ms"];
	        this.qps = source["qps"];
	        this.min_ms = source["min_ms"];
	        this.max_ms = source["max_ms"];
	        this.avg_ms = source["avg_ms"];
	        this.p50_ms = source["p50_ms"];
	        this.p95_ms = source["p95_ms"];
	        this.p99_ms = source["p99_ms"];
	        this.status_counts = source["status_counts"];
	        this.items = this.convertValues(source["items"], BatchCallItem);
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
	export class BatchInvokeRequest {
	    method_id: number;
	    environment_id: number;
	    request_json: string;
	    metadata_json: string;
	    request_type: string;
	    soap_version: string;
	    soap_action: string;
	    total_requests: number;
	    concurrency: number;
	    delay_ms: number;
	    save_history: boolean;
	
	    static createFrom(source: any = {}) {
	        return new BatchInvokeRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.method_id = source["method_id"];
	        this.environment_id = source["environment_id"];
	        this.request_json = source["request_json"];
	        this.metadata_json = source["metadata_json"];
	        this.request_type = source["request_type"];
	        this.soap_version = source["soap_version"];
	        this.soap_action = source["soap_action"];
	        this.total_requests = source["total_requests"];
	        this.concurrency = source["concurrency"];
	        this.delay_ms = source["delay_ms"];
	        this.save_history = source["save_history"];
	    }
	}

}

