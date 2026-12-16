// Where ktonwatch keeps its bearer token, worked out as ktonwatch does (recorder/ktonmcp TokenFile):
// Go's os.UserConfigDir, then kton-cockpit/mcp-token, with the cockpit's other machine configuration
// (ADR-016 section 2). The file it was kept in before, ~/.config/kton/mcp-token, is still read while the
// new one is not there, as ktonwatch does, so a person's existing token keeps working.
'use strict';
const path = require('path');

// configDir: os.UserConfigDir as Go answers it; a relative $XDG_CONFIG_HOME is an error there, and
// ktonwatch then takes ~/.config.
function configDir(env, home, platform) {
  if (platform === 'darwin') return path.join(home, 'Library', 'Application Support');
  if (platform === 'win32') return env.APPDATA || path.join(home, '.config');
  const x = env.XDG_CONFIG_HOME;
  return x && path.isAbsolute(x) ? x : path.join(home, '.config');
}

const newTokenFile = (env, home, platform) => path.join(configDir(env, home, platform), 'kton-cockpit', 'mcp-token');
const oldTokenFile = (home) => path.join(home, '.config', 'kton', 'mcp-token');

// holdsToken: a file that holds a token, as ktonwatch takes the old file (at least 32 characters); an empty or
// truncated old file is no token, and ktonwatch makes a new one in the new place.
function holdsToken(f) {
  try { return require('fs').readFileSync(f, 'utf8').trim().length >= 32; } catch { return false; }
}

// tokenFile: the file to read the token from: the new one, else the old one when only it is there and holds a
// token (holds: holdsToken, or exists in a test that gives no content).
function tokenFile(env, home, platform, exists, holds = exists) {
  const now = newTokenFile(env, home, platform), old = oldTokenFile(home);
  return !exists(now) && holds(old) ? old : now;
}

module.exports = { configDir, newTokenFile, oldTokenFile, tokenFile, holdsToken };
