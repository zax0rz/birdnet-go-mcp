#!/usr/bin/env node

/**
 * birdnet-go-mcp npx runner
 * Detects platform/arch, downloads pre-compiled native Go binary on demand,
 * caches it locally, and executes it with inherited stdio for pure JSON-RPC / CLI.
 */

const os = require('os');
const fs = require('fs');
const path = require('path');
const https = require('https');
const crypto = require('crypto');
const { spawn, execFileSync } = require('child_process');

const pkg = require('../package.json');
const VERSION = pkg.version;
const REPO = 'zax0rz/birdnet-go-mcp';
const MAX_REDIRECTS = 5;
const ALLOWED_HOSTS = new Set([
  'github.com',
  'objects.githubusercontent.com',
  'release-assets.githubusercontent.com',
]);

function getBinaryName() {
  const platform = os.platform();
  const arch = os.arch();

  let osName = '';
  let archName = '';

  if (platform === 'darwin') {
    osName = 'darwin';
  } else if (platform === 'linux') {
    osName = 'linux';
  } else if (platform === 'win32') {
    osName = 'windows';
  } else {
    throw new Error(`Unsupported operating system: ${platform}`);
  }

  if (arch === 'x64') {
    archName = 'amd64';
  } else if (arch === 'arm64') {
    archName = 'arm64';
  } else if (arch === 'arm') {
    archName = 'armv7';
  } else {
    throw new Error(`Unsupported architecture: ${arch}`);
  }

  const ext = platform === 'win32' ? '.exe' : '';
  return `birdnet-mcp-${osName}-${archName}${ext}`;
}

function getCacheDir() {
  const home = os.homedir();
  if (os.platform() === 'win32') {
    return path.join(process.env.LOCALAPPDATA || path.join(home, 'AppData', 'Local'), 'birdnet-go-mcp');
  }
  return path.join(home, '.cache', 'birdnet-go-mcp');
}

function validateDownloadURL(rawUrl) {
  let parsed;
  try {
    parsed = new URL(rawUrl);
  } catch (_) {
    throw new Error(`Invalid download URL: ${rawUrl}`);
  }
  if (parsed.protocol !== 'https:' || !ALLOWED_HOSTS.has(parsed.hostname)) {
    throw new Error(`Disallowed download host: ${parsed.hostname}`);
  }
  return parsed.toString();
}

function downloadFile(url, dest, redirectsLeft = MAX_REDIRECTS) {
  const safeUrl = validateDownloadURL(url);
  return new Promise((resolve, reject) => {
    https.get(safeUrl, (res) => {
      if (res.statusCode >= 300 && res.statusCode < 400 && res.headers.location) {
        res.resume();
        if (redirectsLeft <= 0) {
          return reject(new Error('Too many redirects while downloading binary'));
        }
        const nextUrl = new URL(res.headers.location, safeUrl).toString();
        return downloadFile(nextUrl, dest, redirectsLeft - 1).then(resolve).catch(reject);
      }

      if (res.statusCode !== 200) {
        res.resume();
        return reject(new Error(`Download failed with HTTP ${res.statusCode} from ${safeUrl}`));
      }

      const file = fs.createWriteStream(dest, { mode: 0o755 });
      res.pipe(file);
      file.on('finish', () => file.close(resolve));
      file.on('error', (err) => {
        fs.unlink(dest, () => reject(err));
      });
    }).on('error', reject);
  });
}

function fetchText(url, redirectsLeft = MAX_REDIRECTS) {
  const safeUrl = validateDownloadURL(url);
  return new Promise((resolve, reject) => {
    https.get(safeUrl, (res) => {
      if (res.statusCode >= 300 && res.statusCode < 400 && res.headers.location) {
        res.resume();
        if (redirectsLeft <= 0) {
          return reject(new Error('Too many redirects while fetching checksums'));
        }
        const nextUrl = new URL(res.headers.location, safeUrl).toString();
        return fetchText(nextUrl, redirectsLeft - 1).then(resolve).catch(reject);
      }
      if (res.statusCode !== 200) {
        res.resume();
        return reject(new Error(`Checksum fetch failed with HTTP ${res.statusCode}`));
      }
      const chunks = [];
      let total = 0;
      res.on('data', (chunk) => {
        total += chunk.length;
        if (total > 1024 * 1024) {
          res.destroy(new Error('Checksum file too large'));
          return;
        }
        chunks.push(chunk);
      });
      res.on('end', () => resolve(Buffer.concat(chunks).toString('utf8')));
      res.on('error', reject);
    }).on('error', reject);
  });
}

function verifyChecksum(filePath, binName, checksumText) {
  let expected = null;
  for (const line of checksumText.split(/\r?\n/)) {
    const match = line.trim().match(/^([a-fA-F0-9]{64})\s+\*?(.+)$/);
    if (match && match[2].trim() === binName) {
      expected = match[1].toLowerCase();
      break;
    }
  }
  if (!expected) {
    throw new Error(`No checksum entry found for ${binName}`);
  }
  const actual = crypto.createHash('sha256').update(fs.readFileSync(filePath)).digest('hex');
  if (actual !== expected) {
    throw new Error(`Checksum mismatch for ${binName}`);
  }
}

async function resolveBinary() {
  const binName = getBinaryName();
  const ext = os.platform() === 'win32' ? '.exe' : '';

  // 1. Check if binary exists in local repo (development/CI mode)
  const candidateLocalPaths = [
    path.join(__dirname, '..', 'dist', binName),
    path.join(__dirname, '..', binName),
    path.join(__dirname, '..', `birdnet-mcp${ext}`),
  ];
  for (const candidate of candidateLocalPaths) {
    if (fs.existsSync(candidate)) {
      return candidate;
    }
  }

  // 2. Check if cached binary exists
  const cacheDir = path.join(getCacheDir(), `v${VERSION}`);
  const cachedBin = path.join(cacheDir, binName);
  if (fs.existsSync(cachedBin)) {
    return cachedBin;
  }

  // 3. Download from GitHub Releases
  fs.mkdirSync(cacheDir, { recursive: true });
  const downloadUrl = `https://github.com/${REPO}/releases/download/v${VERSION}/${binName}`;
  const tmpDest = path.join(cacheDir, `${binName}.tmp`);

  process.stderr.write(`[birdnet-go-mcp] Downloading native binary for ${os.platform()}-${os.arch()} (v${VERSION})...\n`);

  try {
    const checksumUrl = `https://github.com/${REPO}/releases/download/v${VERSION}/checksums.txt`;
    const [checksumText] = await Promise.all([
      fetchText(checksumUrl),
      downloadFile(downloadUrl, tmpDest),
    ]);
    verifyChecksum(tmpDest, binName, checksumText);
    fs.chmodSync(tmpDest, 0o755);

    // On macOS Apple Silicon / Intel, ad-hoc codesign the binary to satisfy AMFI
    if (os.platform() === 'darwin') {
      try {
        execFileSync('codesign', ['-s', '-', '--force', tmpDest], { stdio: 'ignore' });
      } catch (_) {}
    }

    fs.renameSync(tmpDest, cachedBin);
    return cachedBin;
  } catch (err) {
    if (fs.existsSync(tmpDest)) {
      fs.unlinkSync(tmpDest);
    }
    throw new Error(`Failed to download binary: ${err.message}\nMake sure your platform (${os.platform()}-${os.arch()}) is supported in release v${VERSION}.`);
  }
}

async function main() {
  try {
    const binPath = await resolveBinary();
    const args = process.argv.slice(2);

    const child = spawn(binPath, args, {
      stdio: 'inherit',
      env: process.env,
    });

    child.on('error', (err) => {
      console.error(`[birdnet-go-mcp] Failed to run binary: ${err.message}`);
      process.exit(1);
    });

    child.on('close', (code) => {
      process.exit(code || 0);
    });

    // Forward signals
    process.on('SIGINT', () => child.kill('SIGINT'));
    process.on('SIGTERM', () => child.kill('SIGTERM'));
  } catch (err) {
    console.error(`[birdnet-go-mcp] Error: ${err.message}`);
    process.exit(1);
  }
}

main();
