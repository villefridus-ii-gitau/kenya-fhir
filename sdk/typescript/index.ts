/**
 * TypeScript SDK client for the Kenya DHA FHIR R4 Integration Engine HTTP API.
 *
 * Compatible with Node.js 22+ and browser environments via the standard `fetch` API.
 *
 * @packageDocumentation
 */

/** Canonical module identifier for one of the six Kenya DHA Implementation Guides. */
export type KenyaGuideID = 'core' | 'eclaims' | 'kps' | 'erx' | 'ems' | 'nccp';

/** Runtime list of valid guide IDs for callers using plain JavaScript. */
export const KNOWN_GUIDES: readonly KenyaGuideID[] = Object.freeze(['core', 'eclaims', 'kps', 'erx', 'ems', 'nccp'] as KenyaGuideID[]);

function editDistance(a: string, b: string): number {
  const prev = Array.from({ length: b.length + 1 }, (_, i) => i);
  const curr = new Array<number>(b.length + 1).fill(0);
  for (let i = 1; i <= a.length; i++) {
    curr[0] = i;
    for (let j = 1; j <= b.length; j++) {
      const cost = a[i - 1] === b[j - 1] ? 0 : 1;
      curr[j] = Math.min(curr[j - 1] + 1, prev[j] + 1, prev[j - 1] + cost);
    }
    for (let j = 0; j <= b.length; j++) prev[j] = curr[j];
  }
  return prev[b.length];
}

/** Return a "did you mean" suffix for a mistyped identifier, or ''. */
function didYouMean(value: unknown, candidates: readonly string[]): string {
  if (typeof value !== 'string' || !value.trim()) return '';
  const needle = value.trim().toLowerCase();
  let best = '';
  let bestDistance = Infinity;
  for (const candidate of candidates) {
    const distance = editDistance(needle, candidate.toLowerCase());
    if (distance < bestDistance) {
      bestDistance = distance;
      best = candidate;
    }
  }
  const threshold = Math.max(2, Math.min(6, Math.floor(needle.length / 2) + 1));
  if (!best || bestDistance > threshold) return '';
  return ` (did you mean '${best}'?)`;
}

const GUIDE_ALIASES: Record<string, KenyaGuideID> = {
  'ke.fhir.core': 'core',
  'kenya-core': 'core',
  'fhir.kenyacore': 'core',
  'ke.fhir.eclaims': 'eclaims',
  'fhir.kenyaclaimsig': 'eclaims',
  claims: 'eclaims',
  'ke.fhir.patient-summary': 'kps',
  'ke.fhir.kps': 'kps',
  'patient-summary': 'kps',
  'ke.fhir.eprescription': 'erx',
  'ke.fhir.erx': 'erx',
  eprescription: 'erx',
  'fhir.kenyaemergencyig': 'ems',
  'ke.fhir.ems': 'ems',
  'kenya-emergency': 'ems',
  'ke.fhir.nccp': 'nccp',
  'kenya-nccp': 'nccp',
  'nccp-oncology': 'nccp',
};

/** Canonicalize a guide spelling (casing/whitespace/alias) or throw with a hint. */
function normalizeGuide(guide: unknown): KenyaGuideID {
  if (typeof guide !== 'string') {
    throw new TypeError(`guide must be a string, got ${typeof guide}`);
  }
  const key = guide.trim().toLowerCase();
  if ((KNOWN_GUIDES as readonly string[]).includes(key)) return key as KenyaGuideID;
  const aliased = GUIDE_ALIASES[key];
  if (aliased) return aliased;
  throw new Error(
    `Unknown Kenya DHA guide ${JSON.stringify(guide)}${didYouMean(guide, [...KNOWN_GUIDES, ...Object.keys(GUIDE_ALIASES)])}`,
  );
}

function assertGuide(guide: unknown): asserts guide is KenyaGuideID {
  normalizeGuide(guide);
}

function assertPlainObject(value: unknown, name: string): asserts value is Record<string, unknown> {
  if (value === null || typeof value !== 'object' || Array.isArray(value)) {
    throw new TypeError(`${name} must be an object`);
  }
}

function assertNonEmptyString(value: unknown, name: string): asserts value is string {
  if (typeof value !== 'string' || !value.trim()) {
    throw new TypeError(`${name} must be a non-empty string`);
  }
}

/** Reject NaN/Infinity and pathological nesting before JSON.stringify can
 * silently turn them into null or throw an opaque TypeError. */
function assertJsonValue(value: unknown, path: string, depth: number): void {
  if (depth > 100) throw new TypeError(`${path} exceeds maximum nesting depth`);
  if (typeof value === 'number') {
    if (!Number.isFinite(value)) throw new TypeError(`non-finite number at ${path}`);
    return;
  }
  if (Array.isArray(value)) {
    value.forEach((item, i) => assertJsonValue(item, `${path}[${i}]`, depth + 1));
    return;
  }
  if (value !== null && typeof value === 'object') {
    for (const [key, item] of Object.entries(value)) {
      assertJsonValue(item, path ? `${path}.${key}` : key, depth + 1);
    }
  }
}

function assertArrayField(data: unknown, field: string): unknown[] {
  if (data === null || typeof data !== 'object') {
    throw new Error('engine returned an invalid response (expected an object)');
  }
  const value = (data as Record<string, unknown>)[field];
  if (value === undefined) return [];
  if (!Array.isArray(value)) {
    throw new Error(`engine response field '${field}' is not an array`);
  }
  return value;
}

/** Publication and build metadata for a Kenya DHA Implementation Guide. */
export interface GuideDescriptor {
  id: KenyaGuideID;
  package_name: string;
  aliases: string[];
  title: string;
  version: string;
  fhir_version: string;
  status: 'active' | 'draft';
  build_maturity: string;
  not_for_publication: boolean;
  manifest_url_field: string;
  canonical_url: string;
  download_url: string;
  sha256: string;
  dependencies: Record<string, string>;
  jurisdiction: string;
  expected_upstream_mismatches: number;
}

/** Single conformance, terminology, cardinality, or maturity notice. */
export interface ValidationIssue {
  severity: 'error' | 'warning' | 'information';
  code: string;
  path?: string;
  message: string;
}

/** Aggregated validation report for a FHIR R4 resource or Bundle. */
export interface ValidationResult {
  valid: boolean;
  guide: KenyaGuideID;
  guide_version: string;
  guide_status: 'active' | 'draft';
  build_maturity: string;
  dependency_mode: 'embedded-r4' | 'pinned-cache';
  profile_url?: string;
  issues: ValidationIssue[];
}

/** Result returned by {@link KenyaFHIRClient.toFHIR}. */
export interface TransformResult {
  resource: Record<string, unknown>;
  validation: ValidationResult;
}

/** Input item passed to {@link KenyaFHIRClient.composeBundle}. */
export interface BundleItem {
  MappingName?: string;
  Record?: Record<string, unknown>;
  Resource?: Record<string, unknown>;
  Method?: 'POST' | 'PUT';
}

/** Predefined domain route paths keyed by route ID so callers never mistype URLs. */
export const PREDEFINED_ROUTES = Object.freeze({
  'core.patient.to_fhir': '/v1/core/patients',
  'core.patient.from_fhir': '/v1/core/patients/reverse',
  'core.patient.validate': '/v1/core/patients/validate',
  'eclaims.claim.to_fhir': '/v1/eclaims/claims',
  'eclaims.claim.validate': '/v1/eclaims/claims/validate',
  'kps.condition.to_fhir': '/v1/kps/conditions',
  'kps.condition.validate': '/v1/kps/conditions/validate',
  'erx.medication_request.to_fhir': '/v1/erx/medication-requests',
  'erx.medication_request.validate': '/v1/erx/medication-requests/validate',
  'ems.incident.to_fhir': '/v1/ems/incidents',
  'ems.incident.validate': '/v1/ems/incidents/validate',
  'nccp.oncology_claim.to_fhir': '/v1/nccp/oncology-claims',
  'nccp.oncology_claim.validate': '/v1/nccp/oncology-claims/validate',
} as const);

export type PredefinedRouteID = keyof typeof PREDEFINED_ROUTES;

/** Metadata for a built-in or imported Kenya DHA HTTP route. */
export interface RouteSpec {
  id: string;
  method: string;
  path: string;
  guide?: KenyaGuideID;
  version?: string;
  profile?: string;
  mapping?: string;
  mode?: string;
  source_table?: string;
  expected_resource?: string;
  strict?: boolean;
  description?: string;
}

/** Verification suite report returned by {@link KenyaFHIRClient.runVerification}. */
export interface VerificationReport {
  suite_name: string;
  passed: boolean;
  total_cases: number;
  total_records: number;
  passed_records: number;
  failed_records: number;
  cases: Array<Record<string, unknown>>;
}

/** Result returned by {@link KenyaFHIRClient.composeBundle}. */
export interface BundleResult {
  bundle: Record<string, unknown>;
  validation: ValidationResult;
}

/**
 * HTTP client for a running `kenya-fhir serve` REST server.
 *
 * @example
 * ```ts
 * const client = new KenyaFHIRClient('http://localhost:8080');
 * const res = await client.toFHIR('patient_mapping', {
 *   patient_id: 'P10023',
 *   sha_number: 'SHA-900123',
 *   full_name: 'Jane Wanjiku',
 *   birth_date: '1995-06-10',
 *   gender: 'female',
 * });
 * ```
 */
export class KenyaFHIRClient {
  private readonly baseUrl: URL;
  private readonly apiToken?: string;

  /**
   * Create a client targeting the given `kenya-fhir serve` base URL.
   * @param baseUrl Base URL without trailing slash (defaults to `http://localhost:8080`).
   */
  constructor(baseUrl: string = 'http://localhost:8080', apiToken?: string) {
    if (typeof baseUrl !== 'string' || !baseUrl.trim()) {
      throw new Error('The engine URL must be a non-empty string');
    }
    let endpoint: URL;
    try {
      endpoint = new URL(baseUrl);
    } catch (error) {
      throw new Error('Invalid engine URL', { cause: error });
    }
    if (apiToken !== undefined && typeof apiToken !== 'string') {
      throw new TypeError(`apiToken must be a string, got ${typeof apiToken}`);
    }
    if (apiToken !== undefined && /[\r\n]/.test(apiToken)) {
      throw new Error('apiToken must not contain line breaks');
    }
    const local = ['localhost', '[::1]'].includes(endpoint.hostname) || /^127\.(\d{1,3}\.){2}\d{1,3}$/.test(endpoint.hostname);
    const hasUserinfo = endpoint.username !== '' || endpoint.password !== '' || /:\/\/[^/]*@/.test(baseUrl.trim());
    if (hasUserinfo || endpoint.href.includes('?') || endpoint.href.includes('#') ||
        !(endpoint.protocol === 'https:' || (local && endpoint.protocol === 'http:'))) {
      throw new Error('Use an HTTPS engine URL (HTTP is allowed on loopback) without credentials, a query, or a fragment');
    }
    this.apiToken = apiToken;
    endpoint.pathname = `${endpoint.pathname.replace(/\/+$/, '')}/`;
    this.baseUrl = endpoint;
  }

  /** List all six registered Kenya DHA Implementation Guides and their build maturity metadata. */
  async listGuides(): Promise<GuideDescriptor[]> {
    const data = await this.requestJson<{ guides: GuideDescriptor[] }>('/v1/guides', 'GET');
    return assertArrayField(data, 'guides') as GuideDescriptor[];
  }

  /** List profiles registered for a specific guide (or all guides when omitted). */
  async listProfiles(guide?: KenyaGuideID): Promise<Record<string, unknown>[]> {
    const normalized = guide === undefined ? undefined : normalizeGuide(guide);
    const qs = normalized ? `?guide=${encodeURIComponent(normalized)}` : '';
    const data = await this.requestJson<{ profiles: Record<string, unknown>[] }>(`/v1/profiles${qs}`, 'GET');
    return assertArrayField(data, 'profiles') as Record<string, unknown>[];
  }

  /** List all currently registered mapping specifications on the server. */
  async listMappings(): Promise<Record<string, unknown>[]> {
    const data = await this.requestJson<{ mappings: Record<string, unknown>[] }>('/v1/mappings', 'GET');
    return assertArrayField(data, 'mappings') as Record<string, unknown>[];
  }

  /** Register a YAML or JSON mapping specification on the server. */
  async registerMapping(specYamlOrJson: string): Promise<Record<string, unknown>> {
    assertNonEmptyString(specYamlOrJson, 'specYamlOrJson');
    const data = await this.requestJson<{ mapping: Record<string, unknown> }>('/v1/mappings', 'POST', {
      spec: specYamlOrJson,
    });
    if (data === null || typeof data !== 'object' || typeof data.mapping !== 'object' || data.mapping === null) {
      throw new Error('engine response to registerMapping is missing the registered mapping');
    }
    return data.mapping;
  }

  /** Transform an application record into a validated Kenya-profiled FHIR R4 resource. */
  async toFHIR(mapping: string, record: Record<string, unknown>): Promise<TransformResult> {
    assertNonEmptyString(mapping, 'mapping');
    assertPlainObject(record, 'record');
    const data = await this.requestJson<TransformResult>('/v1/transform/to-fhir', 'POST', { mapping, record });
    if (data === null || typeof data !== 'object' || typeof data.resource !== 'object' || data.resource === null) {
      throw new Error('engine response to toFHIR is missing the transformed resource');
    }
    return data;
  }

  /** Convert an incoming FHIR R4 resource back to the application's schema using a registered mapping. */
  async fromFHIR(mapping: string, resource: Record<string, unknown>, strict = false): Promise<Record<string, unknown>> {
    assertNonEmptyString(mapping, 'mapping');
    assertPlainObject(resource, 'resource');
    if (typeof strict !== 'boolean') {
      throw new TypeError(`strict must be a boolean, got ${typeof strict}`);
    }
    const body = await this.requestJson<{ data: Record<string, unknown> }>('/v1/transform/from-fhir', 'POST', {
      mapping,
      resource,
      strict,
    });
    if (body === null || typeof body !== 'object' || !('data' in body)) {
      throw new Error('engine response to fromFHIR is missing the reverse-mapped data');
    }
    return body.data;
  }

  /** Validate a FHIR R4 resource or Bundle against a Kenya DHA Implementation Guide. */
  async validate(
    guide: KenyaGuideID,
    resource: Record<string, unknown>,
    profile?: string,
  ): Promise<ValidationResult> {
    const normalizedGuide = normalizeGuide(guide);
    assertPlainObject(resource, 'resource');
    if (profile !== undefined && typeof profile !== 'string') {
      throw new TypeError(`profile must be a string, got ${typeof profile}`);
    }
    return this.requestJson<ValidationResult>('/v1/validate', 'POST', { guide: normalizedGuide, resource, profile });
  }

  /** Compose and validate a FHIR R4 Bundle from mapping items or pre-built resources. */
  async composeBundle(
    items: BundleItem[],
    options: { type?: string; useUuids?: boolean; fullUrlBase?: string; resolveRefs?: boolean } = {},
  ): Promise<BundleResult> {
    if (!Array.isArray(items)) {
      throw new TypeError(`items must be an array, got ${items === null ? 'null' : typeof items}`);
    }
    const itemKeys = ['MappingName', 'Mapping', 'Record', 'Resource', 'Method', 'mapping_name', 'mapping', 'record', 'resource', 'method'];
    items.forEach((item, idx) => {
      assertPlainObject(item, `items[${idx}]`);
      for (const key of Object.keys(item)) {
        if (!itemKeys.includes(key)) {
          throw new Error(`Unknown bundle item key '${key}' at index ${idx}${didYouMean(key, itemKeys)}`);
        }
      }
      const method = (item as Record<string, unknown>).Method ?? (item as Record<string, unknown>).method;
      if (method !== undefined && (typeof method !== 'string' || !['POST', 'PUT'].includes(method.toUpperCase()))) {
        throw new Error(`items[${idx}].Method must be 'POST' or 'PUT', got ${JSON.stringify(method)}`);
      }
    });
    if (options === null || typeof options !== 'object' || Array.isArray(options)) {
      throw new TypeError('options must be an object');
    }
    const knownOptions = ['type', 'useUuids', 'fullUrlBase', 'resolveRefs'];
    for (const key of Object.keys(options)) {
      if (!knownOptions.includes(key)) {
        throw new Error(`Unknown composeBundle option '${key}'${didYouMean(key, knownOptions)}`);
      }
    }
    const validTypes = ['transaction', 'transaction-response', 'batch', 'batch-response', 'document', 'message', 'collection', 'history', 'searchset'];
    let bundleType = 'transaction';
    if (options.type !== undefined) {
      if (typeof options.type !== 'string' || !options.type.trim()) {
        throw new TypeError('options.type must be a non-empty string');
      }
      bundleType = options.type.trim().toLowerCase();
      if (!validTypes.includes(bundleType)) {
        throw new Error(`Unknown bundle type ${JSON.stringify(options.type)} (allowed: ${validTypes.join(', ')})${didYouMean(options.type, validTypes)}`);
      }
    }
    for (const [key, value] of [['useUuids', options.useUuids], ['resolveRefs', options.resolveRefs]] as const) {
      if (value !== undefined && typeof value !== 'boolean') {
        throw new TypeError(`options.${key} must be a boolean, got ${typeof value}`);
      }
    }
    if (options.fullUrlBase !== undefined && typeof options.fullUrlBase !== 'string') {
      throw new TypeError(`options.fullUrlBase must be a string, got ${typeof options.fullUrlBase}`);
    }
    if (items.length === 0) {
      throw new Error('composeBundle requires at least one item');
    }
    return this.requestJson<BundleResult>('/v1/bundle', 'POST', {
      type: bundleType,
      use_uuids: options.useUuids ?? true,
      full_url_base: options.fullUrlBase,
      resolve_refs: options.resolveRefs ?? true,
      items,
    });
  }

  /** Export a registered mapping specification as an HL7 FHIR R4 StructureMap resource. */
  async exportStructureMap(mapping: string): Promise<Record<string, unknown>> {
    assertNonEmptyString(mapping, 'mapping');
    return this.requestJson<Record<string, unknown>>(
      `/v1/structuremap?mapping=${encodeURIComponent(mapping)}`,
      'GET',
    );
  }

  /** List all built-in and imported predefined Kenya DHA routes. */
  async listRoutes(): Promise<{ builtin: RouteSpec[]; imported: RouteSpec[]; routes: RouteSpec[] }> {
    return this.requestJson<{ builtin: RouteSpec[]; imported: RouteSpec[]; routes: RouteSpec[] }>('/v1/routes', 'GET');
  }

  /** Import a predefined route pack (`"all"`, `"core"`, etc.) or custom YAML/JSON RoutePack. */
  async importRoutes(packOrSpec: { pack?: string; guides?: string[]; spec?: string }): Promise<RouteSpec[]> {
    assertPlainObject(packOrSpec, 'importRoutes argument');
    const knownKeys = ['pack', 'guides', 'spec'];
    for (const key of Object.keys(packOrSpec)) {
      if (!knownKeys.includes(key)) {
        throw new Error(`Unknown importRoutes key '${key}'${didYouMean(key, knownKeys)} (allowed: pack, guides, spec)`);
      }
    }
    const selectors = [packOrSpec.pack !== undefined, packOrSpec.guides !== undefined, packOrSpec.spec !== undefined].filter(Boolean).length;
    if (selectors === 0) {
      throw new Error('importRoutes requires one of pack, guides or spec');
    }
    if (selectors > 1) {
      throw new Error("importRoutes accepts only one of pack, guides or spec");
    }
    const body: { pack?: string; guides?: string[]; spec?: string } = {};
    if (packOrSpec.guides !== undefined) {
      if (!Array.isArray(packOrSpec.guides)) {
        throw new TypeError('importRoutes guides must be an array of guide IDs');
      }
      body.guides = packOrSpec.guides.map((guide) => normalizeGuide(guide));
    }
    if (packOrSpec.pack !== undefined) {
      if (typeof packOrSpec.pack !== 'string') {
        throw new TypeError(`importRoutes pack must be a string, got ${typeof packOrSpec.pack}`);
      }
      const cleaned = packOrSpec.pack.trim().toLowerCase();
      body.pack = cleaned === 'all' || cleaned === 'none' ? cleaned : normalizeGuide(packOrSpec.pack);
    }
    if (packOrSpec.spec !== undefined) {
      assertNonEmptyString(packOrSpec.spec, 'importRoutes spec');
      body.spec = packOrSpec.spec;
    }
    const data = await this.requestJson<{ imported: RouteSpec[] }>('/v1/routes/import', 'POST', body);
    return assertArrayField(data, 'imported') as RouteSpec[];
  }

  /** Invoke a predefined route by its {@link PredefinedRouteID} or path without mistyping URLs. */
  async callRoute<T = Record<string, unknown>>(
    routeIdOrPath: PredefinedRouteID | string,
    payload: Record<string, unknown>,
  ): Promise<T> {
    if (typeof routeIdOrPath !== 'string' || !routeIdOrPath.trim()) {
      throw new TypeError('A route ID or path string is required');
    }
    assertPlainObject(payload, 'payload');
    const routeKey = routeIdOrPath.trim();
    if (routeKey.includes('?')) {
      throw new Error('callRoute path must not contain a query string');
    }
    let resolved: string;
    if (Object.hasOwn(PREDEFINED_ROUTES, routeKey)) {
      resolved = PREDEFINED_ROUTES[routeKey as PredefinedRouteID];
    } else if (routeKey.startsWith('/')) {
      resolved = routeKey;
    } else if (routeKey.includes('/')) {
      // Explicit relative custom path (e.g. "v1/custom/route").
      resolved = `/${routeKey}`;
    } else {
      // A bare token that is not a known route ID is almost certainly a
      // mistyped route ID, not a custom path: fail loudly instead of
      // silently POSTing to /<token>.
      const hint = didYouMean(routeKey, Object.keys(PREDEFINED_ROUTES));
      throw new Error(
        `Unknown predefined route ${JSON.stringify(routeIdOrPath)}${hint} (custom paths must start with '/')`,
      );
    }
    return this.requestJson<T>(resolved, 'POST', payload);
  }

  /** Execute an API expectation verification suite against inline records or the server's configured connector. */
  async runVerification(suite: Record<string, unknown>): Promise<VerificationReport> {
    assertPlainObject(suite, 'suite');
    if (!Array.isArray(suite.cases) || suite.cases.length === 0) {
      throw new Error('verification suite must include at least one case');
    }
    return this.requestJson<VerificationReport>('/v1/verify/run', 'POST', suite);
  }

  private async requestJson<T>(path: string, method: 'GET' | 'POST', body?: unknown): Promise<T> {
    if (!path.startsWith('/') || path.startsWith('//') || path.includes('\\') || path.includes('#')) {
      throw new Error('Expected a route path relative to the engine URL');
    }
    const endpoint = new URL(`.${path}`, this.baseUrl);
    if (!endpoint.pathname.startsWith(this.baseUrl.pathname)) {
      throw new Error('Route path must stay within the configured engine URL');
    }
    const init: RequestInit = {
      method,
      headers: {
        'Content-Type': 'application/json',
        ...(this.apiToken ? { Authorization: `Bearer ${this.apiToken}` } : {}),
      },
      redirect: 'error',
      signal: AbortSignal.timeout(30_000),
    };
    if (body !== undefined) {
      assertJsonValue(body, 'body', 0);
      let serialized: string;
      try {
        serialized = JSON.stringify(body);
      } catch (error) {
        throw new TypeError(
          `request body is not JSON-serializable: ${error instanceof Error ? error.message : String(error)}`,
        );
      }
      if (serialized === undefined) throw new TypeError('request body is not JSON-serializable');
      const bytes = new TextEncoder().encode(serialized);
      if (bytes.length > 4 << 20) throw new Error("Engine request exceeds 4 MiB");
      init.body = bytes;
    }
    let res: Response;
    try {
      res = await fetch(endpoint, init);
    } catch (error) {
      throw new Error(
        `${method} ${path} failed: ${error instanceof Error ? error.message : String(error)}`,
        { cause: error },
      );
    }
    const reader = res.body?.getReader();
    if (!reader) {
      if (!res.ok) throw new Error(`${method} ${path} failed (${res.status})`);
      throw new Error('Empty engine response');
    }
    const decoder = new TextDecoder();
    const chunks: string[] = [];
    let size = 0;
    let text: string;
    try {
      while (true) {
        const { done, value } = await reader.read();
        if (done) break;
        size += value.byteLength;
        if (size > 8 << 20) {
          await reader.cancel();
          throw new Error('Engine response exceeds 8 MiB');
        }
        chunks.push(decoder.decode(value, { stream: true }));
      }
      chunks.push(decoder.decode());
      text = chunks.join('');
    } finally {
      reader.releaseLock();
    }
    if (!res.ok) {
      let detail = '';
      try {
        const parsed: unknown = JSON.parse(text);
        if (parsed !== null && typeof parsed === 'object' && 'error' in parsed) {
          detail = String((parsed as { error: unknown }).error);
        }
      } catch {
        detail = text.trim();
      }
      const suffix = detail ? `: ${detail.slice(0, 500)}` : '';
      throw new Error(`${method} ${path} failed (${res.status})${suffix}`);
    }
    try {
      return JSON.parse(text) as T;
    } catch (error) {
      throw new Error(
        `engine returned an invalid JSON response for ${method} ${path}: ${error instanceof Error ? error.message : String(error)}`,
      );
    }
  }
}
