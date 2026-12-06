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
  };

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
          $('progress-title').textContent = 'Export complete!';
          $('progress-detail').textContent = 'Your browser download should begin automatically.';
          $('progress-bar').value = 100;
          $('progress-percent').textContent = '100%';
          $('btn-cancel-job').hidden = true;
          $('btn-export').disabled = false;

          const dlURL = `/api/jobs/${encodeURIComponent(jobId)}/download`;
          $('ready-filename').textContent = msg.output || 'hudl-export.mp4';
          $('ready-size').textContent = msg.bytes ? ` (${formatBytes(msg.bytes)})` : '';
          $('btn-download-again').href = dlURL;
          $('btn-download-again').setAttribute('download', msg.output || '');
          $('download-ready').hidden = false;

          // Trigger browser download immediately
          const a = document.createElement('a');
          a.href = dlURL;
          a.download = msg.output || '';
          document.body.appendChild(a);
          a.click();
          a.remove();
          break;
        }
        case 'error':
          closeSSE();
          showExportError(msg.message || 'Export failed.');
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

  init();
})();
