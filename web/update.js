(() => {
  const el = id => document.getElementById('release' + id);
  const button = el('Check'), note = el('Note'), dialog = el('Dialog');
  const later = el('Later'), install = el('Install'), progress = el('Progress'), status = el('Status');
  const icons = {
    current: 'M20 6 9 17l-5-5',
    ready: 'M12 3v12m-5-5 5 5 5-5M4 16v4h16v-4',
    busy: 'M21 12a9 9 0 1 1-9-9',
    retry: 'M21 4v6h-6M21 10a9 9 0 1 0-2 8'
  };
  let next = '', timer, checking = false, installing = false;
  function show(state, text, tip, detail = '') {
    button.dataset.state = state;
    button.title = tip;
    button.setAttribute('aria-label', text + '. ' + tip);
    button.querySelector('span').textContent = text;
    button.querySelector('path').setAttribute('d', icons[state]);
    note.textContent = detail;
    note.hidden = !detail;
  }
  async function check(manual = false, retry = true) {
    if (checking || installing || dialog.open) return;
    clearTimeout(timer);
    checking = button.disabled = true;
    next = '';
    show('busy', 'Checking…', 'Looking for updates');
    try {
      const res = await fetch('/api/update', {cache: 'no-store'});
      const data = await res.json();
      if (res.ok && data.portable) {button.hidden = true; return;}
      if (!res.ok || typeof data.available !== 'boolean') {
        const reason = data.error || 'Could not check for updates. Please try again.';
        show('retry', 'Retry check', reason, manual ? reason : '');
        if (retry && /temporarily|could not reach/i.test(reason)) {
          timer = setTimeout(() => check(false, false), 60000);
        }
        return;
      }
      if (data.available && data.version) {
        next = data.version;
        show('ready', 'Update available', 'Review WILMA ' + next);
      } else {
        show('current', 'Up to date', 'Check for updates');
      }
    } catch {
      const reason = 'Could not contact WILMA. Reopen the app and try again.';
      show('retry', 'Retry check', reason, manual ? reason : '');
    } finally {
      checking = button.disabled = false;
    }
  }
  button.hidden = false;
  button.onclick = () => {
    if (!next) return check(true);
    el('Title').textContent = 'Get WILMA ' + next;
    progress.hidden = status.hidden = true;
    install.hidden = false;
    later.textContent = 'Later';
    dialog.showModal();
  };
  later.onclick = () => dialog.close();
  dialog.oncancel = event => { if (installing) event.preventDefault(); };
  install.onclick = async () => {
    if (!next || installing) return;
    installing = install.disabled = later.disabled = button.disabled = true;
    status.textContent = 'Checking the release…';
    status.hidden = progress.hidden = false;
    progress.removeAttribute('value');
    let active = true;
    async function poll() {
      if (!active) return;
      try {
        const res = await fetch('/api/update/progress', {cache: 'no-store'});
        const data = await res.json();
        if (active && data.total > 0) {
          progress.value = Math.min(100, Math.floor(100 * data.received / data.total));
          status.textContent = progress.value === 100 ? 'Verifying the download…' : 'Downloading · ' + progress.value + '%';
        }
      } catch { /* The installation request reports the final result. */ }
      if (active) setTimeout(poll, 500);
    }
    setTimeout(poll, 350);
    let error = 'The update stopped. Close WILMA and reopen it to check your version.';
    try {
      const res = await fetch('/api/update?version=' + encodeURIComponent(next), {method:'POST'});
      const data = await res.json();
      active = false;
      if (res.ok && data.restart === true) {
        status.textContent = 'Restarting WILMA…';
        progress.value = 100;
        window.closeStudio();
        return;
      }
      // Never show raw OS errors, paths, or server responses in the dialog.
      if (/^(Finish |Release changed|WILMA could not verify|Incomplete or changed|This release needs|Could not reach|Wild Sanctum |Updates are|Too many checks|The release is)/.test(data.error)) {
        error = data.error;
      } else {
        error = 'WILMA could not install this update. Close other copies and try again.';
      }
    } catch { /* Keep a useful recovery action even if the local service exits. */ }
    active = false;
    installing = install.disabled = later.disabled = button.disabled = false;
    progress.hidden = install.hidden = true;
    status.textContent = error;
    later.textContent = 'Close';
    later.focus();
    next = '';
    show('retry', 'Retry check', 'Check for updates');
  };
  check();
  setInterval(() => check(), 12 * 60 * 60 * 1000);
})();
