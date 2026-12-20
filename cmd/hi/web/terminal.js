// Lightweight ANSI terminal renderer for the remote tool.
const esc = (s) => String(s).replace(/[&<>"']/g, (c) => ({
  '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
}[c]));

export class MiniTerm {
  constructor(el, input, maxLines = 2000) {
    this.el = el;
    this.input = input;
    this.maxLines = maxLines;
    this.lines = [''];
    this.row = 0;
    this.col = 0;
    this.pending = '';
    this.frame = 0;
    this.saved = { row: 0, col: 0 };
  }

  focus() {
    if (this.input) this.input.focus({ preventScroll: true });
  }

  reset() {
    this.lines = [''];
    this.row = 0;
    this.col = 0;
    this.pending = '';
    this.render();
  }

  destroy() {
    if (this.frame) cancelAnimationFrame(this.frame);
    this.frame = 0;
    this.el.innerHTML = '';
  }

  write(text) {
    if (!text) return;
    this.pending += text;
    this.process();
    this.schedule();
  }

  line() {
    while (this.lines.length <= this.row) this.lines.push('');
    return this.lines[this.row];
  }

  putChar(ch) {
    let line = this.line();
    if (this.col > line.length) line += ' '.repeat(this.col - line.length);
    line = line.slice(0, this.col) + ch + line.slice(this.col + 1);
    this.lines[this.row] = line;
    this.col++;
  }

  newline() {
    this.row++;
    this.col = 0;
    while (this.lines.length <= this.row) this.lines.push('');
    this.trim();
  }

  trim() {
    if (this.lines.length > this.maxLines) {
      const drop = this.lines.length - this.maxLines;
      this.lines.splice(0, drop);
      this.row = Math.max(0, this.row - drop);
    }
  }

  process() {
    let i = 0;
    const s = this.pending;
    while (i < s.length) {
      const ch = s[i];
      if (ch === '\x1b') {
        const consumed = this.escape(s.slice(i));
        if (consumed === -1) break;
        i += consumed;
        continue;
      }
      i++;
      if (ch === '\r') this.col = 0;
      else if (ch === '\n') this.newline();
      else if (ch === '\b') this.col = Math.max(0, this.col - 1);
      else if (ch === '\t') {
        const target = (Math.floor(this.col / 8) + 1) * 8;
        let line = this.line();
        if (line.length < target) line += ' '.repeat(target - line.length);
        this.lines[this.row] = line;
        this.col = target;
      } else if (ch === '\x07') {
        // bell
      } else if (ch.charCodeAt(0) >= 32 || ch === '\u00a0') {
        if (ch === '\ufe0f') continue;
        this.putChar(ch);
      }
    }
    this.pending = s.slice(i);
  }

  escape(s) {
    if (s.length < 2) return -1;
    const type = s[1];
    if (type === '[') {
      const m = s.match(/^\x1b\[([0-9;?]*)([@-~])/);
      if (!m) return s.length > 32 ? 2 : -1;
      this.csi(m[1], m[2]);
      return m[0].length;
    }
    if (type === ']') {
      const m = s.match(/^\x1b\][^\x07\x1b]*(\x07|\x1b\\)/);
      if (m) return m[0].length;
      return s.length > 512 ? 2 : -1;
    }
    if (type === '(' || type === ')' || type === '#') return Math.min(s.length, 3);
    if (type === '7') { this.saved = { row: this.row, col: this.col }; return 2; }
    if (type === '8') { this.row = this.saved.row; this.col = this.saved.col; return 2; }
    return 2;
  }

  csi(rawParams, final) {
    const parts = rawParams.replace(/[?]/g, '').split(';').map((p) => (p === '' ? 0 : parseInt(p, 10)));
    const n = (idx, def = 1) => {
      const v = parts[idx];
      return Number.isFinite(v) && v > 0 ? v : def;
    };
    switch (final) {
      case 'A': this.row = Math.max(0, this.row - n(0)); break;
      case 'B': this.row = Math.min(this.lines.length - 1, this.row + n(0)); break;
      case 'C': this.col += n(0); break;
      case 'D': this.col = Math.max(0, this.col - n(0)); break;
      case 'E': this.row = Math.min(this.lines.length - 1, this.row + n(0)); this.col = 0; break;
      case 'F': this.row = Math.max(0, this.row - n(0)); this.col = 0; break;
      case 'G': this.col = Math.max(0, n(0) - 1); break;
      case 'H':
      case 'f':
        this.row = Math.max(0, (parts[0] || 1) - 1);
        this.col = Math.max(0, (parts[1] || 1) - 1);
        while (this.lines.length <= this.row) this.lines.push('');
        break;
      case 'd': this.row = Math.max(0, n(0) - 1); break;
      case 'J':
        if ((parts[0] || 0) === 2 || (parts[0] || 0) === 3) {
          this.lines = [''];
          this.row = 0;
          this.col = 0;
        } else if ((parts[0] || 0) === 0) {
          this.lines[this.row] = this.line().slice(0, this.col);
          this.lines = this.lines.slice(0, this.row + 1);
        } else {
          this.lines[this.row] = ' '.repeat(this.col) + this.line();
          for (let r = 0; r < this.row; r++) this.lines[r] = '';
        }
        break;
      case 'K': {
        const mode = parts[0] || 0;
        const line = this.line();
        if (mode === 2) this.lines[this.row] = '';
        else if (mode === 0) this.lines[this.row] = line.slice(0, this.col);
        else this.lines[this.row] = ' '.repeat(this.col) + line.slice(this.col);
        break;
      }
      case 'P': {
        const line = this.line();
        this.lines[this.row] = line.slice(0, this.col) + line.slice(this.col + n(0));
        break;
      }
      case 'X': {
        const line = this.line();
        const cnt = n(0);
        this.lines[this.row] = line.slice(0, this.col) + ' '.repeat(cnt) + line.slice(this.col + cnt);
        break;
      }
      case 'S':
        for (let k = 0; k < n(0); k++) { this.lines.shift(); this.row = Math.max(0, this.row - 1); }
        break;
      case 'T': {
        for (let k = 0; k < n(0); k++) this.lines.splice(this.row, 0, '');
        this.trim();
        break;
      }
      case 's': this.saved = { row: this.row, col: this.col }; break;
      case 'u': this.row = this.saved.row; this.col = this.saved.col; break;
      default: break;
    }
    while (this.lines.length <= this.row) this.lines.push('');
  }

  schedule() {
    if (this.frame) return;
    this.frame = requestAnimationFrame(() => {
      this.frame = 0;
      this.render();
    });
  }

  render() {
    const shown = this.lines.slice(-this.maxLines);
    const rowOffset = this.lines.length - shown.length;
    const rendered = shown.map((line, idx) => {
      const realRow = idx + rowOffset;
      if (realRow !== this.row) return esc(line);
      let cursorRow = line;
      if (cursorRow.length < this.col) cursorRow += ' '.repeat(this.col - cursorRow.length);
      return `${esc(cursorRow.slice(0, this.col))}<span class="cursor"></span>${esc(cursorRow.slice(this.col))}`;
    });
    this.el.innerHTML = rendered.join('\n');
    this.el.scrollTop = this.el.scrollHeight;
  }
}
