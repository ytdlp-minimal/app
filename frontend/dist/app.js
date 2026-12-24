const result = document.querySelector('#result');
const output = document.querySelector('#output');
const download = document.querySelector('#download');
const url = document.querySelector('#url');
const quality = document.querySelector('#quality');
const format = document.querySelector('#format');
const formatHint = document.querySelector('#format-hint');
const tools = document.querySelector('#tools');
const check = document.querySelector('#check');
const update = document.querySelector('#update');
const version = document.querySelector('#version');
const refreshStatus = document.querySelector('#refresh-status');
let activityFile = '';
let activityTail = '';
let activityErrorKey = '';

let api;
let ready = false;
let hasYTDLP = false;
let starting = false;
let running = false;
let queue = {active: null, waiting: [], limit: 10};
let queueKey = '';
let failureKey = '';
let polling = false;
let connecting = false;
let versionChecking = false;
let lastJob = '';
let jobKind = '';
let resizeWindowSection = async () => {};
let resizeReady = Promise.resolve();

function updateControls() {
  const updating = running && jobKind === 'update';
  download.disabled = !ready || starting || updating || connecting || versionChecking || queue.waiting.length >= queue.limit;
  download.textContent = queue.active ? 'Add to queue' : format.value === 'mp3' ? 'Download audio' : 'Download video';
  url.disabled = starting || updating;
  quality.disabled = starting || updating || format.value === 'mp3';
  format.disabled = starting || updating;
  update.disabled = !hasYTDLP || starting || running || connecting || versionChecking;
  check.disabled = connecting || starting || running || versionChecking;
}

const formatHints = {
  auto: 'Uses the best available source streams within the selected quality.',
  mp4: 'Uses available MP4 video and M4A audio streams without video re-encoding.',
  mkv: 'Merges video and audio into MKV without video re-encoding.',
  webm: 'Uses available WebM video and audio streams without video re-encoding.',
  mp3: 'Extracts audio as MP3. Video resolution does not apply.',
};

function updateFormat() {
  download.textContent = format.value === 'mp3' ? 'Download audio' : 'Download video';
  formatHint.textContent = formatHints[format.value] || '';
  updateControls();
}

async function withTimeout(promise, label, ms = 10000) {
  let timer;
  try {
    return await Promise.race([
      promise,
      new Promise((_, reject) => {
        timer = setTimeout(() => reject(new Error(`${label} timed out`)), ms);
      }),
    ]);
  } finally {
    clearTimeout(timer);
  }
}

function describeError(error) {
  return error instanceof Error ? error.message : String(error);
}

function renderTools(s) {
  hasYTDLP = !!s.ytdlp;
  const items = [['yt-dlp.exe', s.ytdlp], ['ffmpeg.exe', s.ffmpeg], ['ffprobe.exe', s.ffprobe]];
  ready = items.every(([, ok]) => ok);
  document.querySelector('#tool-count').textContent = items.filter(([, ok]) => ok).length + '/3 ready';
  tools.replaceChildren(...items.map(([name, ok]) => {
    const row = document.createElement('div');
    row.className = 'tool';
    const label = document.createElement('span');
    label.textContent = name;
    const state = document.createElement('span');
    state.className = ok ? 'tool-icon icon-check' : 'tool-icon icon-cross';
    state.setAttribute('role', 'img');
    state.setAttribute('aria-label', ok ? 'Available' : 'Not available');
    state.title = ok ? 'Available' : 'Not available';
    row.append(label, state);
    return row;
  }));
}

async function refreshVersion() {
  if (!hasYTDLP) {
    version.textContent = 'yt-dlp version: not available';
    return;
  }
  versionChecking = true;
  updateControls();
  version.textContent = 'yt-dlp version: checking...';
  try {
    const value = await withTimeout(api.GetYTDLPVersion(), 'Version check');
    version.textContent = 'yt-dlp version: ' + value;
  } catch (error) {
    version.textContent = 'yt-dlp version: ' + describeError(error);
  } finally {
    versionChecking = false;
    updateControls();
  }
}

async function refresh(showResult = false) {
  if (connecting) return;
  connecting = true;
  if (showResult) refreshStatus.textContent = 'Checking...';
  updateControls();
  try {
    if (!api) {
      api = await withTimeout(import('./bindings/ytdlp-minimal/internal/app/appservice.js'), 'Wails bindings');
    }
    if (!window.settingsLoaded) {
      const settings = await api.GetSettings();
      const resolvedTheme = settings.theme === 'light' || settings.theme === 'dark' ? settings.theme : (matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light');
      applyTheme(resolvedTheme);
      document.querySelectorAll('[data-theme-choice]').forEach(button => { button.disabled = false; });
      quality.value = settings.quality || 'best'; format.value = settings.format || 'auto';
      window.settingsLoaded = true; updateFormat();
      if (settings.theme !== resolvedTheme) saveSettings();
    }
    const s = await withTimeout(api.GetStatus(), 'Tool check');
    renderTools(s);
    if (showResult) refreshStatus.textContent = ready ? 'All tools ready' : 'Some tools missing';
    if (!starting && !running) result.textContent = ready ? 'Ready to download.' : 'Check the data/tools folder.';
    const versionRefreshed = await poll();
    if (!running && !versionRefreshed) await refreshVersion();
  } catch (error) {
    ready = false;
    hasYTDLP = false;
    result.textContent = 'Connection error: ' + describeError(error);
    tools.textContent = 'Unable to check local tools.';
    if (showResult) refreshStatus.textContent = 'Check failed';
  } finally {
    connecting = false;
    updateControls();
  }
}

async function poll() {
  if (!api || polling || starting) return;
  polling = true;
  try {
    queue = await withTimeout(api.GetQueue(), 'Download status');
    const s = queue.activity;
    await renderQueue();
    jobKind = s.operation || jobKind;
    running = s.state === 'running';
    const isUpdate = s.operation === 'update';
    const status = result;
    appendActivitySnapshot(s);
    const line = (s.output || '').match(/\[download\]\s+[\d.]+%[^\r\n]*/g)?.at(-1);
    const percentage = line?.match(/([\d.]+)%/)?.[1];
    const progressRow = document.querySelector('#progress-row');
    progressRow.hidden = queue.active?.state !== 'Downloading' || percentage == null;
    if (!progressRow.hidden) {
      const speed = line.match(/\bat\s+(\S+\/s)\b/)?.[1];
      const eta = line.match(/\bETA\s+([\d:]+)/)?.[1];
      document.querySelector('#progress').style.width = percentage + '%';
      document.querySelector('#progress-track').setAttribute('aria-valuenow', percentage);
      const detail = document.querySelector('#progress-detail');
      const stats = [percentage + '%', speed, eta && 'ETA ' + eta].filter(Boolean).join(' · ');
      detail.textContent = detail.title = stats;
    }
    const failure = isUpdate && s.state === 'failed' ? s.logFile : queue.last?.state === 'Failed' ? queue.last.id : '';
    if (failure && failure !== failureKey) {
      failureKey = failure;
      bootstrap.Collapse.getOrCreateInstance(document.querySelector('#activity-panel'), {toggle: false}).show();
    }
    if (s.state === 'running') status.textContent = isUpdate ? 'Checking for updates...' : (queue.active?.state || 'Downloading') + '...';
    if (s.state === 'done') status.textContent = isUpdate ? 'Update check complete.' : 'Download complete. Check the Downloads folder.';
    if (s.state === 'failed') status.textContent = (isUpdate ? 'Update failed: ' : 'Download failed: ') + s.error;
    if (s.state === 'cancelled') status.textContent = 'Download cancelled.';
    const jobKey = `${s.logFile}:${s.state}`;
    if (isUpdate && (s.state === 'done' || s.state === 'failed') && lastJob !== jobKey) {
      lastJob = jobKey;
      const current = await withTimeout(api.GetStatus(), 'Tool check');
      renderTools(current);
      await refreshVersion();
      return true;
    }
  } catch (error) {
    result.textContent = 'Status error: ' + describeError(error);
  } finally {
    polling = false;
    updateControls();
  }
}

document.querySelector('#download-form').addEventListener('submit', async event => {
  event.preventDefault();
  if (!api || download.disabled) return;
  jobKind = 'download';
  starting = true;
  updateControls();

  try {
    await withTimeout(api.StartDownload(url.value.trim(), format.value === 'mp3' ? 'best' : quality.value, format.value), 'Start download');
    running = true;
  } catch (error) {
    result.textContent = 'Unable to start download: ' + describeError(error);
  } finally {
    starting = false;
    updateControls();
  }
  await poll();
});

format.addEventListener('change', updateFormat);

check.addEventListener('click', () => refresh(true));
update.addEventListener('click', async () => {
  if (!api || !hasYTDLP || starting || running || connecting || versionChecking) return;
  jobKind = 'update';
  starting = true;
  updateControls();
  bootstrap.Collapse.getOrCreateInstance(document.querySelector('#activity-panel'), {toggle: false}).show();
  appendActivity('Starting yt-dlp updater...\n');
  try {
    await withTimeout(api.StartUpdate(), 'Start update');
    running = true;
  } catch (error) {
    appendActivity('Unable to start update: ' + describeError(error) + '\n');
  } finally {
    starting = false;
    updateControls();
  }
  await poll();
});
updateFormat();
refresh();
setInterval(() => { if (running || queue.active) poll(); }, 500);

let settingsSaveQueue = Promise.resolve();
function applyTheme(theme) {
  document.documentElement.dataset.theme = theme;
  document.documentElement.dataset.bsTheme = theme;
  document.querySelectorAll('[data-theme-choice]').forEach(button => button.setAttribute('aria-pressed', String(button.dataset.themeChoice === theme)));
}
function saveSettings() {
  if (!api || !window.settingsLoaded) return;
  const settings = {theme: document.documentElement.dataset.theme, quality: quality.value, format: format.value};
  settingsSaveQueue = settingsSaveQueue.then(() => api.SaveSettings(settings)).catch(error => { result.textContent = 'Unable to save settings: ' + describeError(error); });
}
document.querySelectorAll('[data-theme-choice]').forEach(button => button.addEventListener('click', () => { applyTheme(button.dataset.themeChoice); saveSettings(); }));
quality.addEventListener('change', saveSettings);
format.addEventListener('change', saveSettings);
document.querySelector('#paste').addEventListener('click', async () => { try { url.value = await navigator.clipboard.readText(); } catch (error) { result.textContent = 'Clipboard unavailable: ' + describeError(error); } });
document.querySelector('#open-downloads').addEventListener('click', async () => { try { await api.OpenDownloads(); } catch (error) { result.textContent = 'Unable to open Downloads: ' + describeError(error); } });


async function changeQueue(action) {
  try {
    await action();
    await poll();
  } catch (error) {
    result.textContent = describeError(error);
  }
}

async function renderQueue() {
  const {active, waiting, limit} = queue;
  const key = JSON.stringify([active, waiting, limit]);
  if (key === queueKey) return;
  queueKey = key;
  const section = document.querySelector('#download-queue');
  const visible = !!active || waiting.length > 0;
  document.querySelector('#queue-count').textContent = waiting.length + '/' + limit + ' waiting';
  document.querySelector('#clear-queue').disabled = !waiting.length;
  function row(job, active) {
    const item = document.createElement(active ? 'div' : 'li');
    item.className = 'queue-row';
    const label = document.createElement('span');
    label.className = 'queue-label';
    const quality = job.format === 'mp3' ? 'Audio only' : job.quality === 'best' ? 'Best' : job.quality + 'p';
    const title = document.createElement('span');
    title.className = 'queue-title';
    title.textContent = job.title || (job.titlePending ? 'Fetching title...' : job.url);
    title.title = title.textContent;
    const details = document.createElement('span');
    details.className = 'queue-details';
    details.textContent = [job.state, quality, job.format.toUpperCase()].join(' · ');
    label.append(title, details);
    const cancel = document.createElement('button');
    cancel.type = 'button';
    cancel.className = active ? 'queue-action active-action' : 'queue-action';
    const actionLabel = active ? 'Cancel download' : 'Remove from queue';
    cancel.setAttribute('aria-label', actionLabel);
    cancel.title = actionLabel;
    const icon = document.createElement('span');
    icon.className = 'tool-icon icon-cross';
    icon.setAttribute('aria-hidden', 'true');
    cancel.append(icon);
    cancel.disabled = job.state === 'Cancelling';
    cancel.addEventListener('click', () => changeQueue(() => api.CancelDownload(job.id)));
    item.append(label, cancel);
    return item;
  }
  document.querySelector('#active-download').replaceChildren(...(active ? [row(active, true)] : []));
  document.querySelector('#waiting-downloads').replaceChildren(...waiting.map(job => row(job, false)));
  if (visible !== !section.hidden) {
    await resizeReady;
    if (visible) {
      // Measure the section out of flow before revealing it, so resizing the
      // native window does not briefly introduce a page scrollbar.
      const measurement = section.cloneNode(true);
      measurement.hidden = false;
      measurement.style.cssText = 'position: fixed; visibility: hidden; top: 0; left: 0; width: ' + section.parentElement.clientWidth + 'px';
      section.parentElement.append(measurement);
      const height = measurement.getBoundingClientRect().height;
      measurement.remove();
      await resizeWindowSection(section, height);
      section.hidden = false;
    } else {
      section.hidden = true;
      await resizeWindowSection(section, 0);
    }
  }
}
document.querySelector('#clear-queue').addEventListener('click', () => changeQueue(() => api.ClearQueue()));

function appendActivity(text) {
  output.append(document.createTextNode(text));
  output.scrollTop = output.scrollHeight;
}

function appendActivitySnapshot(status) {
  if (!status.logFile) return;
  if (activityFile !== status.logFile) {
    activityFile = status.logFile;
    activityTail = '';
    appendActivity('\n--- ' + (status.operation === 'update' ? 'yt-dlp update' : 'Download') + ' ---\n');
  }
  const next = status.output || '';
  if (next !== activityTail) {
    let overlap = Math.min(activityTail.length, next.length);
    while (overlap > 0 && !activityTail.endsWith(next.slice(0, overlap))) overlap--;
    appendActivity(next.slice(overlap));
    activityTail = next;
  }
  const errorKey = status.logFile + ':' + status.error;
  if (status.state === 'failed' && status.error && errorKey !== activityErrorKey) {
    activityErrorKey = errorKey;
    appendActivity('\nError: ' + status.error + '\n');
  }
}

// Resize only when an accordion changes state. Window dimensions and Wails
// screen work areas use logical coordinates, as do CSS pixel measurements.
async function installAccordionResizing() {
  let nativeWindow;
  try {
    ({ Window: nativeWindow } = await import('/wails/runtime.js'));
  } catch (error) {
    console.warn('Window resizing unavailable:', error);
    return;
  }

  const growth = new Map();
  let pending = Promise.resolve();

  for (const panel of document.querySelectorAll('.accordion-collapse')) {
    panel.addEventListener('shown.bs.collapse', () => {
      const height = Math.ceil(panel.getBoundingClientRect().height);
      pending = pending.then(() => resize(panel, height)).catch(console.warn);
    });
    panel.addEventListener('hidden.bs.collapse', () => {
      pending = pending.then(() => resize(panel, 0)).catch(console.warn);
    });
  }

  async function resize(panel, requestedGrowth) {
    if (await nativeWindow.IsMaximised() || await nativeWindow.IsFullscreen()) {
      growth.set(panel, 0);
      return;
    }
    const [size, position, screen] = await Promise.all([
      nativeWindow.Size(), nativeWindow.Position(), nativeWindow.GetScreen(),
    ]);
    if (!screen?.WorkArea) return;
    const previous = growth.get(panel) || 0;
    let change;
    if (requestedGrowth) {
      const available = Math.max(0, screen.WorkArea.Y + screen.WorkArea.Height - position.y - size.height);
      change = Math.min(requestedGrowth, available);
      growth.set(panel, change);
    } else {
      change = -Math.min(previous, Math.max(0, size.height - 100));
      growth.delete(panel);
    }
    if (change) await nativeWindow.SetSize(size.width, Math.round(size.height + change));
  }
  resizeWindowSection = (panel, height) => {
    pending = pending.then(() => resize(panel, height)).catch(console.warn);
    return pending;
  };
}
resizeReady = installAccordionResizing();
