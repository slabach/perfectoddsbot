import { spawn } from 'node:child_process';

const targetUrl = process.argv[2] || process.env.ACTIVITY_TUNNEL_TARGET || 'http://localhost:5173';
const tunnelName = process.env.CLOUDFLARE_TUNNEL_NAME || 'perfectoddsbot-dev';

console.log(`[Activity Tunnel] Starting Cloudflare tunnel "${tunnelName}" -> ${targetUrl}`);

const child = spawn('cloudflared', ['tunnel', 'run', '--url', targetUrl, tunnelName], {
  stdio: 'inherit',
});

child.on('error', (err) => {
  if (err && 'code' in err && err.code === 'ENOENT') {
    console.error('\n[Activity Tunnel] "cloudflared" is not installed yet.');
    console.error('Run this one-time setup on your Mac:');
    console.error('  brew install cloudflared');
    console.error('  cloudflared tunnel login');
    console.error(`  cloudflared tunnel create ${tunnelName}`);
    console.error(`  cloudflared tunnel route dns ${tunnelName} dev-activity.perfectfall.com\n`);
  } else {
    console.error('[Activity Tunnel] Failed to start cloudflared:', err.message);
  }
  process.exit(1);
});

const forwardSignal = (signal) => {
  if (!child.killed) {
    child.kill(signal);
  }
};

process.on('SIGINT', () => forwardSignal('SIGINT'));
process.on('SIGTERM', () => forwardSignal('SIGTERM'));

child.on('exit', (code) => {
  process.exit(code ?? 0);
});
