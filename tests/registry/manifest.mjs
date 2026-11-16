// Read public synthetic registry content from the same loopback as the real Feature client.
import { createHash } from 'node:crypto';
import { writeFile } from 'node:fs/promises';

const [url, destination] = process.argv.slice(2);
let response;

for (let attempt = 0; attempt < 50; attempt += 1) {
  try {
    response = await fetch(url, {
      headers: { Accept: 'application/vnd.oci.image.manifest.v1+json' },
      signal: AbortSignal.timeout(1000),
    });

    if (response.ok) {
      break;
    }
  } catch {
    // Startup can precede the listener becoming ready.
  }

  await new Promise((resolve) => setTimeout(resolve, 200));
}

if (!response?.ok) {
  throw new Error(`Registry request failed: ${url} (${response?.status})`);
}

const body = Buffer.from(await response.arrayBuffer());
const digest = response.headers.get('docker-content-digest');

if (digest && digest !== `sha256:${createHash('sha256').update(body).digest('hex')}`) {
  throw new Error('Registry digest disagrees with returned immutable content');
}

await writeFile(destination, body);
