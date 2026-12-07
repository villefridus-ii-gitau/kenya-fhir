import assert from 'node:assert/strict';
import http from 'node:http';
import test from 'node:test';

import { KenyaFHIRClient, PREDEFINED_ROUTES } from './dist/index.js';

test('misused TypeScript SDK inputs are rejected with suggestions', async () => {
  assert.throws(() => new KenyaFHIRClient('not a url'), /Invalid engine URL/);
  assert.throws(() => new KenyaFHIRClient(''), /non-empty string/);
  assert.throws(() => new KenyaFHIRClient('https://engine.example.test/fhir?'), /without credentials/);

  const client = new KenyaFHIRClient('http://127.0.0.1:1');
  const prefixed = new KenyaFHIRClient('http://127.0.0.1:1/api/fhir');
  await assert.rejects(() => prefixed.callRoute('/../other', {}), /configured engine URL/);

  await assert.rejects(() => client.listProfiles('coree' as never), /did you mean 'core'/);
  await assert.rejects(
    () => client.validate('erxx' as never, { resourceType: 'Patient' }),
    /did you mean 'erx'/,
  );
  await assert.rejects(() => client.importRoutes({ pack: 'cor' }), /did you mean 'core'/);
  await assert.rejects(
    () => client.callRoute('core.patient.to_fhirr', {}),
    /did you mean 'core.patient.to_fhir'/,
  );
  // A far-miss bare token must not silently become a custom path.
  await assert.rejects(
    () => client.callRoute('totally-bogus-route', {}),
    /Unknown predefined route.*custom paths must start with/,
  );

  // Runtime type validation before anything is sent.
  await assert.rejects(() => client.toFHIR(123 as never, {}), /mapping must be a non-empty string/);
  await assert.rejects(() => client.toFHIR('m', undefined as never), /record must be an object/);
  await assert.rejects(() => client.toFHIR('m', [1, 2] as never), /record must be an object/);
  await assert.rejects(() => client.toFHIR('m', { x: Number.NaN }), /non-finite number/);
  await assert.rejects(() => client.fromFHIR('m', {}, 'false' as never), /strict must be a boolean/);
  await assert.rejects(() => client.validate('core', {}, 123 as never), /profile must be a string/);
  await assert.rejects(() => client.registerMapping(123 as never), /non-empty string/);
  await assert.rejects(() => client.exportStructureMap(''), /non-empty string/);
  await assert.rejects(() => client.callRoute('/v1/core/patients?admin=1', {}), /query string/);
  await assert.rejects(() => client.callRoute(123 as never, {}), /string is required/);
  await assert.rejects(() => client.runVerification({ cases: [] }), /at least one case/);

  // composeBundle option/item validation.
  await assert.rejects(() => client.composeBundle([], { usUuids: false } as never), /did you mean 'useUuids'/);
  await assert.rejects(() => client.composeBundle([], { type: 'transactoin' }), /Unknown bundle type/);
  await assert.rejects(() => client.composeBundle(null as never), /items must be an array/);
  await assert.rejects(() => client.composeBundle([], null as never), /options must be an object/);
  await assert.rejects(() => client.composeBundle([{ resorce: {} } as never]), /did you mean 'Resource'/);

  // importRoutes shape validation.
  await assert.rejects(() => client.importRoutes({}), /one of pack, guides or spec/);
  await assert.rejects(() => client.importRoutes({ pak: 'core' } as never), /Unknown importRoutes key 'pak'/);
  await assert.rejects(() => client.importRoutes({ pack: 'core', guides: ['nccp'] }), /only one of/);
  await assert.rejects(() => client.importRoutes({ guides: 'core' as never }), /array/);

  // Constructor credential/token validation.
  assert.throws(() => new KenyaFHIRClient('https://@127.0.0.1:8080'), /without credentials/);
  assert.throws(() => new KenyaFHIRClient('http://127.0.0.1:8080', 123 as never), /apiToken must be a string/);
  assert.throws(() => new KenyaFHIRClient('http://127.0.0.1:8080', 'tok\nX-Injected: 1'), /line breaks/);

  // Exported tables are frozen at runtime.
  assert.equal(Object.isFrozen(PREDEFINED_ROUTES), true);
  assert.throws(() => {
    (PREDEFINED_ROUTES as Record<string, string>)['evil.route'] = '/evil';
  }, TypeError);
});

test('KenyaFHIRClient exercises all REST SDK methods and error handling', async () => {
  const requests: Array<{ method: string; url: string; body: string }> = [];

  const server = http.createServer((req, res) => {
    const chunks: Buffer[] = [];
    req.on('data', (c) => chunks.push(c));
    req.on('end', () => {
      const body = Buffer.concat(chunks).toString('utf-8');
      requests.push({ method: req.method || '', url: req.url || '', body });

      res.setHeader('Content-Type', 'application/json');
      if (req.url === '/v1/guides') {
        res.end(JSON.stringify({ guides: [{ id: 'core', version: '1.0.0', status: 'active' }] }));
        return;
      }
      if (req.url === '/v1/profiles?guide=core') {
        res.end(JSON.stringify({ profiles: [{ id: 'kenya-core-patient' }] }));
        return;
      }
      if (req.url === '/v1/mappings' && req.method === 'GET') {
        res.end(JSON.stringify({ mappings: [{ name: 'patient_mapping' }] }));
        return;
      }
      if (req.url === '/v1/mappings' && req.method === 'POST') {
        res.statusCode = 201;
        res.end(JSON.stringify({ mapping: { name: 'custom_map' } }));
        return;
      }
      if (req.url === '/v1/transform/to-fhir') {
        res.end(
          JSON.stringify({
            resource: { resourceType: 'Patient', id: 'P10023' },
            validation: { valid: true, guide: 'core', guide_version: '1.0.0', guide_status: 'active', build_maturity: 'ci-local-build', issues: [] },
          }),
        );
        return;
      }
      if (req.url === '/v1/transform/from-fhir') {
        res.end(JSON.stringify({ data: { patient_id: 'P10023' } }));
        return;
      }
      if (req.url === '/v1/validate') {
        res.end(
          JSON.stringify({
            valid: false,
            guide: 'core',
            guide_version: '1.0.0',
            guide_status: 'active',
            build_maturity: 'ci-local-build',
            issues: [{ severity: 'error', code: 'REQUIRED_FIELD_MISSING', message: 'missing field' }],
          }),
        );
        return;
      }
      if (req.url === '/v1/bundle') {
        res.end(
          JSON.stringify({
            bundle: { resourceType: 'Bundle', type: 'transaction' },
            validation: { valid: true, guide: 'core', guide_version: '1.0.0', guide_status: 'active', build_maturity: 'ci-local-build', issues: [] },
          }),
        );
        return;
      }
      if (req.url === '/v1/structuremap?mapping=patient_mapping') {
        res.end(JSON.stringify({ resourceType: 'StructureMap', id: 'patient_mapping' }));
        return;
      }
      if (req.url === '/v1/routes' && req.method === 'GET') {
        res.end(JSON.stringify({ builtin: [], imported: [{ id: 'core.patient.to_fhir', method: 'POST', path: '/v1/core/patients' }], routes: [] }));
        return;
      }
      if (req.url === '/v1/routes/import' && req.method === 'POST') {
        res.statusCode = 201;
        res.end(JSON.stringify({ imported: [{ id: 'core.patient.to_fhir', method: 'POST', path: '/v1/core/patients' }] }));
        return;
      }
      if (req.url === '/v1/core/patients' && req.method === 'POST') {
        res.end(JSON.stringify({ resource: { resourceType: 'Patient', id: 'P10023' }, validation: { valid: true } }));
        return;
      }
      if (req.url === '/v1/verify/run' && req.method === 'POST') {
        res.end(JSON.stringify({ suite_name: 'ts-suite', passed: true, total_cases: 1, total_records: 1, passed_records: 1, failed_records: 0, cases: [] }));
        return;
      }
      res.statusCode = 404;
      res.end(JSON.stringify({ error: 'not found' }));
    });
  });

  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  const addr = server.address();
  assert.ok(addr && typeof addr !== 'string');
  const client = new KenyaFHIRClient(`http://127.0.0.1:${addr.port}/`);

  try {
    const guides = await client.listGuides();
    assert.equal(guides.length, 1);
    assert.equal(guides[0].id, 'core');

    const profiles = await client.listProfiles('core');
    assert.equal(profiles.length, 1);

    const mappings = await client.listMappings();
    assert.equal(mappings.length, 1);

    const registered = await client.registerMapping('name: custom_map');
    assert.equal(registered.name, 'custom_map');

    const tr = await client.toFHIR('patient_mapping', { patient_id: 'P10023' });
    assert.equal(tr.resource.resourceType, 'Patient');
    assert.equal(tr.validation.valid, true);

    const back = await client.fromFHIR('patient_mapping', { resourceType: 'Patient', id: 'P10023' });
    assert.equal(back.patient_id, 'P10023');

    const val = await client.validate('core', { resourceType: 'Patient' }, 'kenya-core-patient');
    assert.equal(val.valid, false);
    assert.equal(val.issues[0].code, 'REQUIRED_FIELD_MISSING');

    const bundled = await client.composeBundle([{ MappingName: 'patient_mapping', Record: { patient_id: 'P10023' } }]);
    assert.equal(bundled.bundle.resourceType, 'Bundle');

    const sm = await client.exportStructureMap('patient_mapping');
    assert.equal(sm.resourceType, 'StructureMap');

    assert.equal(PREDEFINED_ROUTES['core.patient.to_fhir'], '/v1/core/patients');
    const routeCatalog = await client.listRoutes();
    assert.equal(routeCatalog.imported[0].id, 'core.patient.to_fhir');

    const imported = await client.importRoutes({ pack: 'all' });
    assert.equal(imported.length, 1);

    const called = await client.callRoute<{ resource: { resourceType: string } }>('core.patient.to_fhir', { patient_id: 'P10023' });
    assert.equal(called.resource.resourceType, 'Patient');

    const verifyReport = await client.runVerification({ name: 'ts-suite', cases: [{ name: 'c', route_id: 'core.patient.to_fhir', records: [{ patient_id: 'P10023' }] }] });
    assert.equal(verifyReport.passed, true);

    await assert.rejects(() => client.exportStructureMap('missing'), /failed \(404\): not found/);

    // Explicit relative custom paths are still sent (mock 404s them).
    await assert.rejects(() => client.callRoute('v1/custom/route', {}), /failed \(404\)/);
    await assert.rejects(() => client.callRoute('/v1/custom/route', {}), /failed \(404\)/);
  } finally {
    await new Promise<void>((resolve, reject) => server.close((err) => (err ? reject(err) : resolve())));
  }
});
