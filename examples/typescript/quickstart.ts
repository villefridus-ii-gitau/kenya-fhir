/**
 * Quickstart example for the Kenya FHIR TypeScript SDK.
 *
 * Start the server first:
 *   ./bin/kenya-fhir serve --addr 127.0.0.1:8080 --mappings ./examples/mappings
 *
 * Build and run with Node 22.18 or newer:
 *   npm --prefix sdk/typescript ci --ignore-scripts
 *   npm --prefix sdk/typescript run build
 *   node examples/typescript/quickstart.ts
 */

import { KenyaFHIRClient } from '../../sdk/typescript/dist/index.js';

async function main(): Promise<void> {
  const client = new KenyaFHIRClient(process.env.KENYA_FHIR_URL, process.env.KENYA_FHIR_API_TOKEN);

  const guides = await client.listGuides();
  console.log(`Loaded ${guides.length} Kenya DHA guides:`, guides.map((g) => `${g.id}@${g.version}`).join(', '));

  const transformed = await client.toFHIR('patient_mapping', {
    patient_id: 'P10023',
    sha_number: 'SHA-900123',
    full_name: 'Jane Wanjiku',
    birth_date: '1995-06-10',
    gender: 'female',
  });
  console.log('Transformed resource valid:', transformed.validation.valid);

  const reverse = await client.fromFHIR('patient_mapping', transformed.resource);
  console.log('Reverse-mapped full_name:', reverse.full_name);

  const bundleResult = await client.composeBundle([
    {
      MappingName: 'patient_mapping',
      Record: {
        patient_id: 'P10023',
        sha_number: 'SHA-900123',
        full_name: 'Jane Wanjiku',
        birth_date: '1995-06-10',
        gender: 'female',
      },
    },
  ]);
  console.log('Composed Bundle valid:', bundleResult.validation.valid);
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
