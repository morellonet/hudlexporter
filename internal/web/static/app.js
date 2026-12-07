(() => {
  'use strict';

  const $ = (id) => document.getElementById(id);

  const state = {
    inspect: null,
    selectedAngle: '',
    activeJobId: null,
    sse: null,
    loginWS: null,
    pendingInspectURL: null,
    swReg: null,
    deferredInstall: null,
    pushSubscribed: false,
    readyFile: null, // { url, filename, bytes }
  };

  const INSTALL_DISMISSED_KEY = 'hx_install_dismissed';
  const ALERTS_MUTED_KEY = 'hx_alerts_muted';

  const isStandalone = () =>
    window.matchMedia('(display-mode: standalone)').matches || window.navigator.standalone === true;

  const isIOS = () =>
    /iPad|iPhone|iPod/.test(navigator.userAgent) ||
    (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1);

  const isIOSSafari = () =>
    isIOS() && /Safari/.test(navigator.userAgent) && !/CriOS|FxiOS|EdgiOS|OPiOS/.test(navigator.userAgent);

  const isMobileDevice = () =>
    isIOS() || /Android/i.test(navigator.userAgent) || window.matchMedia('(pointer: coarse)').matches;

  function canShareVideoFile() {
    if (typeof navigator.share !== 'function' || typeof navigator.canShare !== 'function' || typeof File !== 'function') {
      return false;
    }
    try {
      return navigator.canShare({ files: [new File([''], 'clip.mp4', { type: 'video/mp4' })] });
    } catch {
      return false;
    }
  }

  function storageGet(k) {
    try { return window.localStorage.getItem(k); } catch { return null; }
  }
  function storageSet(k, v) {
    try { window.localStorage.setItem(k, v); } catch { /* ignore private mode */ }
  }
  function storageRemove(k) {
    try { window.localStorage.removeItem(k); } catch { /* ignore */ }
  }

  function urlBase64ToUint8Array(base64String) {
    const padding = '='.repeat((4 - (base64String.length % 4)) % 4);
    const base64 = (base64String + padding).replace(/-/g, '+').replace(/_/g, '/');
    const raw = atob(base64);
    const out = new Uint8Array(raw.length);
    for (let i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i);
    return out;
  }

  function formatDuration(sec) {
    if (!sec || sec <= 0) return '-';
    const total = Math.round(sec);
    const h = Math.floor(total / 3600);
    const m = Math.floor((total % 3600) / 60);
    const s = total % 60;
    const pad = (n) => String(n).padStart(2, '0');
    return h > 0 ? `${h}:${pad(m)}:${pad(s)}` : `${pad(m)}:${pad(s)}`;
  }

  function formatBytes(b) {
    if (!b || b <= 0) return '';
    if (b >= 1024 ** 3) return `${(b / 1024 ** 3).toFixed(2)} GiB`;
    if (b >= 1024 ** 2) return `${(b / 1024 ** 2).toFixed(1)} MiB`;
    if (b >= 1024) return `${(b / 1024).toFixed(1)} KiB`;
    return `${b} B`;
  }

  function setHudlStatus(signedIn) {
    const pill = $('hudl-status-pill');
    if (signedIn) {
      pill.textContent = 'Signed in to Hudl';
      pill.className = 'pill pill-ok';
      $('btn-signin').hidden = true;
      $('btn-signout').hidden = false;
    } else {
      pill.textContent = 'Not signed in';
      pill.className = 'pill pill-warn';
      $('btn-signin').hidden = false;
      $('btn-signout').hidden = true;
    }
  }

  function showApp(cfg) {
    $('login-section').hidden = true;
    $('passcode-section').hidden = true;
    $('app-workspace').hidden = false;
    $('auth-controls').hidden = false;
    setHudlStatus(Boolean(cfg.hudl_signed_in));

    const user = cfg.user;
    const namedUser = Boolean(user && !user.anonymous && user.name);
    $('app-user-sep').hidden = !namedUser;
    $('app-user-badge').hidden = !namedUser;
    $('btn-app-logout').hidden = !namedUser;
    if (namedUser) {
      $('app-user-badge').textContent = user.name;
    }
    initNotificationsUI();
  }

  function authErrorMessage(code) {
    switch (code) {
      case 'notallowed': return 'That Google account is not on the authorized users list.';
      case 'expired': return 'Sign-in session expired. Please try again.';
      case 'cancelled': return 'Google sign-in was cancelled.';
      case 'google': return 'Could not verify sign-in with Google. Please try again.';
      default: return code ? 'Sign-in failed. Please try again.' : '';
    }
  }

  function showLoginGate(cfg) {
    $('app-workspace').hidden = true;
    $('auth-controls').hidden = true;
    $('passcode-section').hidden = true;
    $('login-section').hidden = false;

    const googleOn = Boolean(cfg.google_enabled);
    const pwOn = Boolean(cfg.password_enabled) || !googleOn;
    $('btn-google-signin').hidden = !googleOn;
    $('login-form').hidden = !pwOn;
    $('login-divider').hidden = !(googleOn && pwOn);

    const params = new URLSearchParams(window.location.search);
    const errCode = params.get('auth_error');
    const errEl = $('login-error');
    if (errCode) {
      errEl.textContent = authErrorMessage(errCode);
      errEl.hidden = false;
      window.history.replaceState({}, '', window.location.pathname);
    } else {
      errEl.hidden = true;
    }
    if (pwOn && !googleOn) {
      $('login-username').focus();
    }
  }

  async function init() {
    try {
      const res = await fetch('/api/session');
      const cfg = await res.json();
      if (cfg.version) $('version-badge').textContent = cfg.version;

      if (cfg.auth_required) {
        showLoginGate(cfg);
      } else if (cfg.passcode_required && !cfg.access_granted) {
        $('login-section').hidden = true;
        $('app-workspace').hidden = true;
        $('auth-controls').hidden = true;
        $('passcode-section').hidden = false;
        $('passcode-input').focus();
      } else {
        showApp(cfg);
      }
    } catch {
      $('app-workspace').hidden = false;
      showInspectError('Unable to connect to hudlexporter server.');
    }
  }

  // Account password login (users.txt)
  $('login-form').addEventListener('submit', async (e) => {
    e.preventDefault();
    const errEl = $('login-error');
    const btn = $('btn-login-submit');
    errEl.hidden = true;
    btn.disabled = true;
    try {
      const res = await fetch('/api/login', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          name: $('login-username').value.trim(),
          password: $('login-password').value,
        }),
      });
      const data = await res.json();
      if (!res.ok) {
        errEl.textContent = data.error || 'Invalid username or password';
        errEl.hidden = false;
        return;
      }
      $('login-password').value = '';
      await init();
    } catch {
      errEl.textContent = 'Connection error';
      errEl.hidden = false;
    } finally {
      btn.disabled = false;
    }
  });

  // App account sign out
  $('btn-app-logout').addEventListener('click', async () => {
    try {
      await fetch('/api/logout', { method: 'POST' });
    } finally {
      state.inspect = null;
      $('clips-section').hidden = true;
      $('progress-section').hidden = true;
      await init();
    }
  });

  // Optional passcode unlock
  $('passcode-form').addEventListener('submit', async (e) => {
    e.preventDefault();
    const errEl = $('passcode-error');
    errEl.hidden = true;
    try {
      const res = await fetch('/api/access', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ passcode: $('passcode-input').value }),
      });
      const data = await res.json();
      if (!res.ok) {
        errEl.textContent = data.error || 'Incorrect passcode';
        errEl.hidden = false;
        return;
      }
      $('passcode-input').value = '';
      await init();
    } catch {
      errEl.textContent = 'Connection error';
      errEl.hidden = false;
    }
  });

  function showInspectError(msg) {
    const el = $('inspect-error');
    el.textContent = msg;
    el.hidden = !msg;
  }

  async function inspectURL(rawURL) {
    showInspectError('');
    $('inspect-loading').hidden = false;
    $('btn-inspect').disabled = true;
    $('clips-section').hidden = true;

    try {
      const res = await fetch('/api/inspect', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ url: rawURL }),
      });
      const data = await res.json();

      if (res.status === 401 && data.code === 'AUTH_REQUIRED') {
        state.pendingInspectURL = rawURL;
        setHudlStatus(false);
        openLoginModal();
        return;
      }
      if (!res.ok) {
        showInspectError(data.error || 'Failed to inspect Hudl link.');
        return;
      }

      setHudlStatus(true);
      state.inspect = data;
      renderClips(data);
      const count = (data.clips || []).length;
      notifyLocal(
        'Clips ready',
        `${data.title || 'Hudl Video'} — ${count} clip${count === 1 ? '' : 's'} found`,
        `hx-inspect-${data.inspect_id || 'latest'}`
      );
    } catch {
      showInspectError('Network error while contacting server.');
    } finally {
      $('inspect-loading').hidden = true;
      $('btn-inspect').disabled = false;
    }
  }

  $('inspect-form').addEventListener('submit', (e) => {
    e.preventDefault();
    const rawURL = $('hudl-url').value.trim();
    if (rawURL) inspectURL(rawURL);
  });

  function renderClips(data) {
    const clips = data.clips || [];
    $('playlist-title').textContent = data.title || 'Hudl Video';
    $('playlist-meta').textContent = `${clips.length} clip${clips.length === 1 ? '' : 's'} available`;

    const tbody = $('clip-tbody');
    tbody.innerHTML = '';

    let angles = [];
    for (const c of clips) {
      if (angles.length === 0 && Array.isArray(c.available_angles) && c.available_angles.length > 1) {
        angles = c.available_angles;
      }
      const tr = document.createElement('tr');
      const dur = (c.end_time_seconds > c.start_time_seconds)
        ? (c.end_time_seconds - c.start_time_seconds)
        : (c.duration_seconds || 0);
      const rng = (c.end_time_seconds > c.start_time_seconds)
        ? `${formatDuration(c.start_time_seconds)}–${formatDuration(c.end_time_seconds)}`
        : 'Full';

      tr.innerHTML = `
        <td class="col-check"><input type="checkbox" class="clip-check" value="${c.index}" checked aria-label="Select clip ${c.index}"></td>
        <td class="col-num">${c.index}</td>
        <td></td>
        <td class="col-range">${rng}</td>
        <td class="col-dur">${formatDuration(dur)}</td>
      `;
      tr.children[2].textContent = c.title || `Clip ${c.index}`;
      tr.addEventListener('click', (ev) => {
        if (ev.target.tagName !== 'INPUT') {
          const cb = tr.querySelector('input');
          cb.checked = !cb.checked;
          updateExportControls();
        }
      });
      tr.querySelector('input').addEventListener('change', updateExportControls);
      tbody.appendChild(tr);
    }

    // Angle selector pills
    const angleGroup = $('angle-group');
    const anglePills = $('angle-pills');
    anglePills.innerHTML = '';
    state.selectedAngle = '';
    if (angles.length > 1) {
      const defaultAngle = (clips[0] && clips[0].angle) || angles[0];
      state.selectedAngle = defaultAngle;
      for (const a of [...angles, 'All']) {
        const btn = document.createElement('button');
        btn.type = 'button';
        btn.className = 'angle-pill';
        btn.setAttribute('role', 'radio');
        btn.setAttribute('aria-checked', String(a === defaultAngle));
        btn.textContent = a;
        btn.addEventListener('click', () => {
          state.selectedAngle = a.toLowerCase() === 'all' ? 'all' : a;
          anglePills.querySelectorAll('.angle-pill').forEach((p) => p.setAttribute('aria-checked', 'false'));
          btn.setAttribute('aria-checked', 'true');
          updateExportControls();
        });
        anglePills.appendChild(btn);
      }
      angleGroup.hidden = false;
    } else {
      angleGroup.hidden = true;
    }

    $('select-actions').hidden = clips.length <= 1;
    $('merge-checkbox').checked = clips.length > 1;
    $('filename-input').value = '';
    $('clips-section').hidden = false;
    updateExportControls();
  }

  function selectedClipIndices() {
    return Array.from(document.querySelectorAll('.clip-check:checked')).map((el) => Number(el.value));
  }

  function updateExportControls() {
    const picked = selectedClipIndices();
    const multi = picked.length > 1 || state.selectedAngle === 'all';
    $('merge-wrap').hidden = !multi;
    $('btn-export').disabled = picked.length === 0;
    if (picked.length === 0) {
      $('btn-export').textContent = 'Select at least 1 clip';
    } else if (multi && $('merge-checkbox').checked) {
      $('btn-export').textContent = `Export & Merge (${picked.length} clips)`;
    } else if (picked.length === 1) {
      $('btn-export').textContent = 'Export & Download MP4';
    } else {
      $('btn-export').textContent = `Export ${picked.length} Clips (.zip)`;
    }
  }

  $('btn-select-all').addEventListener('click', () => {
    document.querySelectorAll('.clip-check').forEach((cb) => { cb.checked = true; });
    updateExportControls();
  });
  $('btn-select-none').addEventListener('click', () => {
    document.querySelectorAll('.clip-check').forEach((cb) => { cb.checked = false; });
    updateExportControls();
  });
  $('merge-checkbox').addEventListener('change', updateExportControls);

  // Start export & listen via SSE
  $('btn-export').addEventListener('click', async () => {
    if (!state.inspect) return;
    const picked = selectedClipIndices();
    if (picked.length === 0) return;

    closeSSE();
    $('export-error').hidden = true;
    $('download-ready').hidden = true;
    $('progress-section').hidden = false;
    $('progress-title').textContent = 'Starting export…';
    $('progress-detail').textContent = 'Preparing job…';
    $('progress-bar').value = 0;
    $('progress-percent').textContent = '0%';
    $('progress-meta').textContent = '';
    $('btn-cancel-job').hidden = false;
    $('btn-export').disabled = true;

    try {
      const res = await fetch('/api/export', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          inspect_id: state.inspect.inspect_id,
          clips: picked.join(','),
          angle: state.selectedAngle,
          quality: $('quality-select').value,
          merge: !$('merge-wrap').hidden && $('merge-checkbox').checked,
          filename: $('filename-input').value.trim(),
        }),
      });
      const data = await res.json();
      if (!res.ok) {
        showExportError(data.error || 'Failed to start export.');
        return;
      }

      state.activeJobId = data.job_id;
      listenJobEvents(data.job_id);
    } catch {
      showExportError('Network error starting export.');
    }
  });

  function listenJobEvents(jobId) {
    const es = new EventSource(`/api/jobs/${encodeURIComponent(jobId)}/events`);
    state.sse = es;

    es.onmessage = (ev) => {
      let msg;
      try { msg = JSON.parse(ev.data); } catch { return; }

      switch (msg.event) {
        case 'queued':
          $('progress-title').textContent = 'Queued…';
          $('progress-detail').textContent = msg.message || 'Waiting for an available export slot…';
          break;
        case 'clip_start':
          $('progress-title').textContent = `Downloading clip ${msg.index} of ${msg.total}`;
          $('progress-detail').textContent = msg.title || '';
          break;
        case 'progress': {
          const total = Math.max(1, msg.total || 1);
          const idx = Math.max(1, msg.index || 1);
          const overall = Math.min(100, (((idx - 1) + (msg.percent || 0) / 100) / total) * 100);
          $('progress-bar').value = overall;
          $('progress-percent').textContent = `${Math.round(overall)}%`;
          const parts = [];
          if (msg.bytes) parts.push(formatBytes(msg.bytes));
          if (msg.speed) parts.push(msg.speed);
          $('progress-meta').textContent = parts.join(' · ');
          break;
        }
        case 'merge_start':
          $('progress-title').textContent = 'Combining clips…';
          $('progress-detail').textContent = `Merging ${msg.clips} clips into ${msg.output || 'MP4'}`;
          $('progress-bar').value = 96;
          $('progress-percent').textContent = '96%';
          break;
        case 'packaging':
          $('progress-title').textContent = 'Packaging clips…';
          $('progress-detail').textContent = msg.message || 'Creating ZIP archive…';
          $('progress-bar').value = 96;
          $('progress-percent').textContent = '96%';
          break;
        case 'ready': {
          closeSSE();
          const outName = msg.output || 'hudl-export.mp4';
          const outBytes = msg.bytes || 0;
          const dlURL = `/api/jobs/${encodeURIComponent(jobId)}/download`;
          const mobile = isMobileDevice();
          const shareVideo = mobile && outName.toLowerCase().endsWith('.mp4') && canShareVideoFile();

          state.readyFile = { url: dlURL, filename: outName, bytes: outBytes };

          $('progress-title').textContent = 'Export complete!';
          $('progress-detail').textContent = mobile
            ? 'Ready! Choose how you want to save your video below.'
            : 'Your browser download should begin automatically.';
          $('progress-bar').value = 100;
          $('progress-percent').textContent = '100%';
          $('btn-cancel-job').hidden = true;
          $('btn-export').disabled = false;

          $('ready-filename').textContent = outName;
          $('ready-size').textContent = outBytes ? ` (${formatBytes(outBytes)})` : '';
          $('save-status').hidden = true;
          $('save-status').textContent = '';

          const dlLink = $('btn-download-again');
          dlLink.href = dlURL;
          dlLink.setAttribute('download', outName);

          const shareBtn = $('btn-share-save');
          if (shareVideo) {
            shareBtn.hidden = false;
            shareBtn.disabled = false;
            shareBtn.textContent = 'Save to Photos / Share…';
            dlLink.textContent = 'Save to Files';
            dlLink.className = 'btn btn-secondary';
          } else {
            shareBtn.hidden = true;
            dlLink.textContent = mobile ? 'Save to Files' : 'Download File';
            dlLink.className = 'btn btn-success';
          }
          $('download-ready').hidden = false;

          notifyLocal(
            'Download ready',
            `${outName}${outBytes ? ` (${formatBytes(outBytes)})` : ''}`,
            `hx-job-${jobId}`
          );

          // Desktop: trigger direct browser download immediately.
          // Mobile (iOS/Android): keep native Save to Photos / Save to Files choices cleanly on screen.
          if (!mobile) {
            const a = document.createElement('a');
            a.href = dlURL;
            a.download = outName;
            document.body.appendChild(a);
            a.click();
            a.remove();
          }
          break;
        }
        case 'error':
          closeSSE();
          showExportError(msg.message || 'Export failed.');
          notifyLocal('Export failed', msg.message || 'Export failed.', `hx-job-${jobId}`);
          break;
      }
    };

    es.onerror = () => {
      // Browser auto-reconnects unless closed on terminal event.
    };
  }

  function showExportError(msg) {
    $('export-error').textContent = msg;
    $('export-error').hidden = false;
    $('btn-cancel-job').hidden = true;
    $('btn-export').disabled = false;
    $('progress-title').textContent = 'Export stopped';
  }

  function closeSSE() {
    if (state.sse) {
      state.sse.close();
      state.sse = null;
    }
  }

  $('btn-cancel-job').addEventListener('click', async () => {
    if (!state.activeJobId) return;
    await fetch(`/api/jobs/${encodeURIComponent(state.activeJobId)}/cancel`, { method: 'POST' });
    closeSSE();
    showExportError('Export cancelled.');
  });

  // Per-user Hudl sign-out
  $('btn-signout').addEventListener('click', async () => {
    await fetch('/api/auth/logout', { method: 'POST' });
    setHudlStatus(false);
    $('clips-section').hidden = true;
  });

  // Interactive per-user Hudl sign-in modal (binary WebSocket JPEG frames -> <canvas>)
  const loginDialog = $('login-dialog');
  const canvas = $('login-canvas');
  const ctx2d = canvas.getContext('2d');

  $('btn-signin').addEventListener('click', () => {
    state.pendingInspectURL = null;
    openLoginModal();
  });

  $('btn-close-login').addEventListener('click', closeLoginModal);
  loginDialog.addEventListener('close', closeLoginWS);

  function openLoginModal() {
    ctx2d.fillStyle = '#0b1120';
    ctx2d.fillRect(0, 0, canvas.width, canvas.height);
    $('login-status').textContent = 'Connecting to Hudl sign-in…';
    if (!loginDialog.open) loginDialog.showModal();
    canvas.focus();

    const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
    const ws = new WebSocket(`${proto}//${location.host}/api/auth/stream`);
    ws.binaryType = 'blob';
    state.loginWS = ws;

    ws.onmessage = async (ev) => {
      if (ev.data instanceof Blob) {
        try {
          const bmp = await createImageBitmap(ev.data);
          ctx2d.drawImage(bmp, 0, 0, canvas.width, canvas.height);
          bmp.close();
        } catch { /* ignore frame decode hiccup */ }
        return;
      }
      let msg;
      try { msg = JSON.parse(ev.data); } catch { return; }
      if (msg.type === 'status') {
        $('login-status').textContent = msg.message;
      } else if (msg.type === 'error') {
        $('login-status').textContent = `Error: ${msg.message}`;
      } else if (msg.type === 'authenticated') {
        setHudlStatus(true);
        const pending = state.pendingInspectURL;
        state.pendingInspectURL = null;
        closeLoginModal();
        if (pending) inspectURL(pending);
      }
    };

    ws.onclose = () => { state.loginWS = null; };
  }

  function closeLoginModal() {
    closeLoginWS();
    if (loginDialog.open) loginDialog.close();
  }

  function closeLoginWS() {
    if (state.loginWS) {
      state.loginWS.close();
      state.loginWS = null;
    }
  }

  function sendInput(payload) {
    if (state.loginWS && state.loginWS.readyState === WebSocket.OPEN) {
      state.loginWS.send(JSON.stringify(payload));
    }
  }

  function canvasCoords(ev) {
    const rect = canvas.getBoundingClientRect();
    return {
      x: ((ev.clientX - rect.left) / rect.width) * canvas.width,
      y: ((ev.clientY - rect.top) / rect.height) * canvas.height,
    };
  }

  function mouseButtonName(b) {
    return b === 2 ? 'right' : b === 1 ? 'middle' : 'left';
  }

  canvas.addEventListener('pointerdown', (ev) => {
    ev.preventDefault();
    canvas.focus();
    const { x, y } = canvasCoords(ev);
    sendInput({ type: 'mouse', action: 'down', x, y, button: mouseButtonName(ev.button) });
  });
  canvas.addEventListener('pointerup', (ev) => {
    ev.preventDefault();
    const { x, y } = canvasCoords(ev);
    sendInput({ type: 'mouse', action: 'up', x, y, button: mouseButtonName(ev.button) });
  });
  let lastMove = 0;
  canvas.addEventListener('pointermove', (ev) => {
    if (ev.pointerType === 'touch' && ev.buttons === 0) return;
    const now = performance.now();
    if (now - lastMove < 40) return;
    lastMove = now;
    const { x, y } = canvasCoords(ev);
    sendInput({ type: 'mouse', action: 'move', x, y });
  });
  canvas.addEventListener('wheel', (ev) => {
    ev.preventDefault();
    const { x, y } = canvasCoords(ev);
    sendInput({ type: 'wheel', x, y, dx: ev.deltaX, dy: ev.deltaY });
  }, { passive: false });

  canvas.addEventListener('keydown', (ev) => {
    if ((ev.metaKey || ev.ctrlKey) && ev.key.toLowerCase() === 'v') return; // allow native paste event
    ev.preventDefault();
    sendInput({
      type: 'key', action: 'down', key: ev.key, code: ev.code,
      shift: ev.shiftKey, ctrl: ev.ctrlKey, alt: ev.altKey, meta: ev.metaKey,
    });
  });
  canvas.addEventListener('keyup', (ev) => {
    ev.preventDefault();
    sendInput({
      type: 'key', action: 'up', key: ev.key, code: ev.code,
      shift: ev.shiftKey, ctrl: ev.ctrlKey, alt: ev.altKey, meta: ev.metaKey,
    });
  });
  canvas.addEventListener('paste', (ev) => {
    const text = (ev.clipboardData || window.clipboardData).getData('text');
    if (text) {
      ev.preventDefault();
      sendInput({ type: 'paste', text });
    }
  });

  $('paste-form').addEventListener('submit', (e) => {
    e.preventDefault();
    const val = $('paste-input').value;
    if (val) {
      sendInput({ type: 'paste', text: val });
      $('paste-input').value = '';
      canvas.focus();
    }
  });

  // Native OS Save to Photos / Share Sheet (iOS 15+ & Android Web Share Level 2)
  $('btn-share-save').addEventListener('click', async () => {
    const info = state.readyFile;
    if (!info) return;
    const btn = $('btn-share-save');
    const statusEl = $('save-status');

    btn.disabled = true;
    btn.textContent = 'Preparing video…';
    statusEl.hidden = false;
    statusEl.textContent = info.bytes > 300 * 1024 * 1024
      ? 'Loading large video for Share Sheet (if this fails on mobile, tap "Save to Files")…'
      : 'Preparing video for Photos / Share Sheet…';

    try {
      const res = await fetch(info.url, { credentials: 'same-origin' });
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const blob = await res.blob();
      const file = new File([blob], info.filename, { type: 'video/mp4' });
      if (!navigator.canShare || !navigator.canShare({ files: [file] })) {
        throw new Error('File sharing unsupported on this browser');
      }
      await navigator.share({
        files: [file],
        title: info.filename,
      });
      statusEl.textContent = 'Shared! Choose "Save Video" to add to Photos or "Save to Files".';
    } catch (err) {
      if (err && err.name === 'AbortError') {
        statusEl.hidden = true;
      } else {
        statusEl.textContent = 'Could not open Share Sheet for this file. Tap "Save to Files" instead.';
      }
    } finally {
      btn.disabled = false;
      btn.textContent = 'Save to Photos / Share…';
    }
  });

  // --- PWA: Service Worker, Dismissible Install Reminder, and OS/Web Push Notifications ---

  function dismissInstallBannerPermanently() {
    storageSet(INSTALL_DISMISSED_KEY, '1');
    state.deferredInstall = null;
    $('install-banner').hidden = true;
  }

  function initInstallReminder() {
    if (isStandalone() || storageGet(INSTALL_DISMISSED_KEY) === '1') {
      $('install-banner').hidden = true;
      return;
    }

    $('btn-dismiss-install').addEventListener('click', dismissInstallBannerPermanently);

    // Android / Desktop Chromium native install prompt
    window.addEventListener('beforeinstallprompt', (e) => {
      e.preventDefault();
      if (storageGet(INSTALL_DISMISSED_KEY) === '1' || isStandalone()) return;
      state.deferredInstall = e;
      $('install-copy').textContent = 'Install as an app for one-tap access, native saving, and download alerts.';
      $('btn-install-app').hidden = false;
      $('install-banner').hidden = false;
    });

    $('btn-install-app').addEventListener('click', async () => {
      if (!state.deferredInstall) return;
      state.deferredInstall.prompt();
      try {
        const choice = await state.deferredInstall.userChoice;
        if (choice && choice.outcome === 'accepted') {
          dismissInstallBannerPermanently();
        }
      } catch { /* ignore */ }
      state.deferredInstall = null;
    });

    window.addEventListener('appinstalled', dismissInstallBannerPermanently);

    // iOS Safari (no beforeinstallprompt API): unobtrusive inline guide
    if (isIOSSafari()) {
      $('install-copy').textContent = 'Tap Share, then "Add to Home Screen" for full-screen app mode and download alerts.';
      $('btn-install-app').hidden = true;
      $('install-banner').hidden = false;
    }
  }

  function updateNotifyButton() {
    const btn = $('btn-notify');
    if (!('Notification' in window)) {
      btn.hidden = true;
      return;
    }
    btn.hidden = false;
    const enabled = Notification.permission === 'granted' && storageGet(ALERTS_MUTED_KEY) !== '1';
    btn.setAttribute('aria-pressed', String(enabled));
    if (Notification.permission === 'denied') {
      btn.textContent = 'Alerts blocked';
      btn.className = 'btn btn-ghost btn-sm';
      btn.disabled = true;
    } else if (enabled) {
      btn.textContent = 'Alerts on';
      btn.className = 'btn btn-notify-on btn-sm';
      btn.disabled = false;
    } else {
      btn.textContent = 'Alerts off';
      btn.className = 'btn btn-ghost btn-sm';
      btn.disabled = false;
    }
  }

  async function subscribeWebPush() {
    if (!state.swReg || !('PushManager' in window)) return false;
    try {
      const keyRes = await fetch('/api/push/key', { credentials: 'same-origin' });
      if (!keyRes.ok) return false;
      const keyData = await keyRes.json();
      if (!keyData.enabled || !keyData.public_key) return false;

      let sub = await state.swReg.pushManager.getSubscription();
      if (!sub) {
        sub = await state.swReg.pushManager.subscribe({
          userVisibleOnly: true,
          applicationServerKey: urlBase64ToUint8Array(keyData.public_key),
        });
      }
      const subRes = await fetch('/api/push/subscribe', {
        method: 'POST',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(sub.toJSON()),
      });
      state.pushSubscribed = subRes.ok;
      return state.pushSubscribed;
    } catch {
      return false;
    }
  }

  async function unsubscribeWebPush() {
    state.pushSubscribed = false;
    if (!state.swReg || !('PushManager' in window)) return;
    try {
      const sub = await state.swReg.pushManager.getSubscription();
      const endpoint = sub ? sub.endpoint : '';
      if (sub) await sub.unsubscribe();
      await fetch('/api/push/unsubscribe', {
        method: 'POST',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ endpoint }),
      });
    } catch { /* ignore */ }
  }

  function initNotificationsUI() {
    updateNotifyButton();
    if ('Notification' in window && Notification.permission === 'granted' && storageGet(ALERTS_MUTED_KEY) !== '1') {
      subscribeWebPush();
    }
  }

  $('btn-notify').addEventListener('click', async () => {
    if (!('Notification' in window)) return;
    const currentlyOn = Notification.permission === 'granted' && storageGet(ALERTS_MUTED_KEY) !== '1';
    if (currentlyOn) {
      storageSet(ALERTS_MUTED_KEY, '1');
      await unsubscribeWebPush();
      updateNotifyButton();
      return;
    }

    storageRemove(ALERTS_MUTED_KEY);
    let perm = Notification.permission;
    if (perm === 'default') {
      try {
        perm = await Notification.requestPermission();
      } catch {
        perm = 'denied';
      }
    }
    if (perm === 'granted') {
      await subscribeWebPush();
      notifyLocal('Alerts enabled', 'You will be notified when Hudl clips are found and downloads are ready.', 'hx-alerts-on');
    }
    updateNotifyButton();
  });

  function notifyLocal(title, body, tag) {
    if (!('Notification' in window) || Notification.permission !== 'granted') return;
    if (storageGet(ALERTS_MUTED_KEY) === '1') return;
    // If server Web Push is active and tab is backgrounded, server push delivers with the same tag.
    if (state.pushSubscribed && document.visibilityState !== 'visible') return;
    const opts = {
      body,
      tag: tag || 'hx-update',
      icon: '/icon-192.png',
      badge: '/icon-maskable-192.png',
      renotify: true,
    };
    if (state.swReg && typeof state.swReg.showNotification === 'function') {
      state.swReg.showNotification(title, opts).catch(() => {});
    } else {
      try { new Notification(title, opts); } catch { /* ignore */ }
    }
  }

  async function registerServiceWorker() {
    if (!('serviceWorker' in navigator)) return;
    try {
      state.swReg = await navigator.serviceWorker.register('/sw.js', { scope: '/' });
      if ('Notification' in window && Notification.permission === 'granted' && storageGet(ALERTS_MUTED_KEY) !== '1') {
        subscribeWebPush();
      }
    } catch { /* ignore SW registration errors in restricted contexts */ }
  }

  initInstallReminder();
  registerServiceWorker();
  init();
})();
