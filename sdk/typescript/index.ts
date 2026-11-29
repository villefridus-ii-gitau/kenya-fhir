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
export const KNOWN_GUIDES: readonly KenyaGuideID[] = ['core', 'eclaims', 'kps', 'erx', 'ems', 'nccp'];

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

function assertGuide(guide: unknown): asserts guide is KenyaGuideID {
  if (typeof guide !== 'string' || !KNOWN_GUIDES.includes(guide as KenyaGuideID)) {
    throw new Error(`Unknown Kenya DHA guide ${JSON.stringify(guide)}${didYouMean(guide, KNOWN_GUIDES)}`);
  }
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
export const PREDEFINED_ROUTES = {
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
} as const;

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
    const local = ['localhost', '[::1]'].includes(endpoint.hostname) || /^127\.(\d{1,3}\.){2}\d{1,3}$/.test(endpoint.hostname);
    if (endpoint.username || endpoint.password || endpoint.href.includes('?') || endpoint.href.includes('#') ||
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
    return data.guides || [];
  }

  /** List profiles registered for a specific guide (or all guides when omitted). */
  async listProfiles(guide?: KenyaGuideID): Promise<Record<string, unknown>[]> {
    if (guide !== undefined) assertGuide(guide);
    const qs = guide ? `?guide=${encodeURIComponent(guide)}` : '';
    const data = await this.requestJson<{ profiles: Record<string, unknown>[] }>(`/v1/profiles${qs}`, 'GET');
    return data.profiles || [];
  }

  /** List all currently registered mapping specifications on the server. */
  async listMappings(): Promise<Record<string, unknown>[]> {
    const data = await this.requestJson<{ mappings: Record<string, unknown>[] }>('/v1/mappings', 'GET');
    return data.mappings || [];
  }

  /** Register a YAML or JSON mapping specification on the server. */
  async registerMapping(specYamlOrJson: string): Promise<Record<string, unknown>> {
    const data = await this.requestJson<{ mapping: Record<string, unknown> }>('/v1/mappings', 'POST', {
      spec: specYamlOrJson,
    });
    return data.mapping;
  }

  /** Transform an application record into a validated Kenya-profiled FHIR R4 resource. */
  async toFHIR(mapping: string, record: Record<string, unknown>): Promise<TransformResult> {
    return this.requestJson<TransformResult>('/v1/transform/to-fhir', 'POST', { mapping, record });
  }

  /** Convert an incoming FHIR R4 resource back to the application's schema using a registered mapping. */
  async fromFHIR(mapping: string, resource: Record<string, unknown>, strict = false): Promise<Record<string, unknown>> {
    const body = await this.requestJson<{ data: Record<string, unknown> }>('/v1/transform/from-fhir', 'POST', {
      mapping,
      resource,
      strict,
    });
    return body.data;
  }

  /** Validate a FHIR R4 resource or Bundle against a Kenya DHA Implementation Guide. */
  async validate(
    guide: KenyaGuideID,
    resource: Record<string, unknown>,
    profile?: string,
  ): Promise<ValidationResult> {
    assertGuide(guide);
    return this.requestJson<ValidationResult>('/v1/validate', 'POST', { guide, resource, profile });
  }

  /** Compose and validate a FHIR R4 Bundle from mapping items or pre-built resources. */
  async composeBundle(
    items: BundleItem[],
    options: { type?: string; useUuids?: boolean; fullUrlBase?: string; resolveRefs?: boolean } = {},
  ): Promise<BundleResult> {
    return this.requestJson<BundleResult>('/v1/bundle', 'POST', {
      type: options.type || 'transaction',
      use_uuids: options.useUuids ?? true,
      full_url_base: options.fullUrlBase,
      resolve_refs: options.resolveRefs ?? true,
      items,
    });
  }

  /** Export a registered mapping specification as an HL7 FHIR R4 StructureMap resource. */
  async exportStructureMap(mapping: string): Promise<Record<string, unknown>> {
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
    if (!packOrSpec || typeof packOrSpec !== 'object') {
      throw new Error('importRoutes requires a pack, guides or spec object');
    }
    const validPacks: string[] = [...KNOWN_GUIDES, 'all', 'none'];
    if (packOrSpec.pack !== undefined && !validPacks.includes(packOrSpec.pack)) {
      throw new Error(
        `Unknown predefined route pack ${JSON.stringify(packOrSpec.pack)}${didYouMean(packOrSpec.pack, validPacks)}`,
      );
    }
    for (const guide of packOrSpec.guides || []) assertGuide(guide);
    const data = await this.requestJson<{ imported: RouteSpec[] }>('/v1/routes/import', 'POST', packOrSpec);
    return data.imported || [];
  }

  /** Invoke a predefined route by its {@link PredefinedRouteID} or path without mistyping URLs. */
  async callRoute<T = Record<string, unknown>>(
    routeIdOrPath: PredefinedRouteID | string,
    payload: Record<string, unknown>,
  ): Promise<T> {
    if (typeof routeIdOrPath !== 'string' || !routeIdOrPath.trim()) {
      throw new Error('A route ID or path is required');
    }
    let resolved: string;
    if (Object.hasOwn(PREDEFINED_ROUTES, routeIdOrPath)) {
      resolved = PREDEFINED_ROUTES[routeIdOrPath as PredefinedRouteID];
    } else if (routeIdOrPath.startsWith('/')) {
      resolved = routeIdOrPath;
    } else {
      const hint = didYouMean(routeIdOrPath, Object.keys(PREDEFINED_ROUTES));
      if (hint) {
        throw new Error(`Unknown predefined route ${JSON.stringify(routeIdOrPath)}${hint}`);
      }
      // Allow custom non-predefined paths (e.g. "v1/custom/route").
      resolved = `/${routeIdOrPath}`;
    }
    return this.requestJson<T>(resolved, 'POST', payload);
  }

  /** Execute an API expectation verification suite against inline records or the server's configured connector. */
  async runVerification(suite: Record<string, unknown>): Promise<VerificationReport> {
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
      const bytes = new TextEncoder().encode(JSON.stringify(body));
      if (bytes.length > 4 << 20) throw new Error("Engine request exceeds 4 MiB");
      init.body = bytes;
    }
    const res = await fetch(endpoint, init);
    if (!res.ok) {
      await res.body?.cancel();
      throw new Error(`${method} ${path} failed (${res.status})`);
    }
    const reader = res.body?.getReader();
    if (!reader) throw new Error('Empty engine response');
    const decoder = new TextDecoder();
    const chunks: string[] = [];
    let size = 0;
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
      return JSON.parse(chunks.join('')) as T;
    } finally {
      reader.releaseLock();
    }
  }
}
