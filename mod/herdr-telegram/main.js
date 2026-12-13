// Herdr App mod for herdr-app-telegram:
// - Auto-starts the Telegram bridge daemon via `hc` when Herdr opens (configurable).
// - Shows a compact live status row in the sidebar (and dot in narrow rail).
// - Opens a popup menu to start/stop/restart/send-test and toggle auto-start.

import { View, div, svg } from "gpui-kit";
import { h_flex, v_flex } from "gpui-base";
import {
  checking, closeOverlay, exec, hc, layout, nextCommand, openOverlay,
  props, setShared, shared, theme, window,
} from "herdr";

const AUTO_START_KEY = "herdr-telegram.autoStart";
const STATE_KEY = "herdr-telegram.state";
const SIDEBAR_ID = "sidebar";
const DEFAULT_SIDEBAR_WIDTH = 268;
const POLL_MS = 15000;

const autoStartEnabled = () => shared(AUTO_START_KEY) !== false;
const icon = (name, size) => svg(`mods/workspace-chrome/${name}.svg`).size(size).flex_none();

function findNode(node, id) {
  if (node?.id === id) return node;
  for (const child of node?.children ?? []) {
    const found = findNode(child, id);
    if (found) return found;
  }
  return null;
}

function parseStatus(res) {
  const out = ((res?.stdout ?? "") + "\n" + (res?.stderr ?? "")).trim();
  const running = /daemon running\s*\(/i.test(out);
  const pidMatch = out.match(/pid[= ](\d+)/i);
  const agentsMatch = out.match(/agents=(\d+)/i);
  const tgMatch = out.match(/telegram=([a-z0-9_-]+)/i);
  const notConfigured = /not configured/i.test(out);
  return {
    running,
    pid: pidMatch ? pidMatch[1] : null,
    agents: agentsMatch ? Number(agentsMatch[1]) : null,
    telegram: tgMatch ? tgMatch[1] : null,
    notConfigured,
    raw: out,
    checkedAt: Date.now(),
  };
}

export default class HerdrTelegram extends View {
  init(_props, cx) {
    const opts = props() ?? {};
    this.isMenu = Boolean(opts.menu);
    this.bin = opts.bin || "herdr-app-tg";
    this.busy = null;
    this.autoTried = false;

    if (checking() || this.isMenu) return;

    this.refresh(cx, true);
    cx.timer.every(POLL_MS, cx => {
      if (window()?.visible && !this.busy) this.refresh(cx, false);
    });
    cx.spawn(async cx => {
      while (true) {
        const cmd = await nextCommand();
        if (!cmd) break;
        this.handleCommand(cmd, cx);
      }
    });
  }

  getState() {
    return shared(STATE_KEY) ?? { running: false, pid: null, agents: null, telegram: null, notConfigured: false };
  }

  setState(next) {
    setShared(STATE_KEY, next);
  }

  handleCommand(cmd, cx) {
    if (cmd === "start") this.startDaemon(cx);
    else if (cmd === "stop") this.stopDaemon(cx);
    else if (cmd === "restart") this.restartDaemon(cx);
    else if (cmd === "send-test") this.sendTest(cx);
  }

  refresh(cx, allowAutoStart) {
    cx.spawn(async cx => {
      try {
        const res = await exec(this.bin, ["status"], { timeout: 5000 });
        const st = parseStatus(res);
        this.setState(st);
        if (allowAutoStart && !this.autoTried && !st.running && !st.notConfigured && autoStartEnabled()) {
          this.autoTried = true;
          await this.spawnDaemon();
          const after = await exec(this.bin, ["status"], { timeout: 5000 });
          this.setState(parseStatus(after));
        }
      } catch (e) {
        this.setState({
          running: false,
          error: String(e?.message ?? e),
          checkedAt: Date.now(),
        });
      }
      cx.notify();
    });
  }

  async spawnDaemon() {
    await hc(["run", "--bg", "--outlive-parent", "--name", "herdr-app-tg", "--", this.bin, "daemon"]);
    await new Promise(r => setTimeout(r, 2500));
  }

  startDaemon(cx, closeMenu = false) {
    if (this.busy) return;
    this.busy = "Starting…";
    cx.notify();
    cx.spawn(async cx => {
      try {
        await this.spawnDaemon();
        const res = await exec(this.bin, ["status"], { timeout: 5000 });
        this.setState(parseStatus(res));
      } catch (e) {
        this.setState({ ...this.getState(), running: false, error: String(e?.message ?? e) });
      } finally {
        this.busy = null;
        if (closeMenu && props()?.overlay) closeOverlay(props().overlay);
        cx.notify();
      }
    });
  }

  stopDaemon(cx, closeMenu = false) {
    if (this.busy) return;
    this.busy = "Stopping…";
    cx.notify();
    cx.spawn(async cx => {
      try {
        await exec(this.bin, ["stop"], { timeout: 8000 });
        const res = await exec(this.bin, ["status"], { timeout: 5000 });
        this.setState(parseStatus(res));
      } catch (e) {
        this.setState({ ...this.getState(), error: String(e?.message ?? e) });
      } finally {
        this.busy = null;
        if (closeMenu && props()?.overlay) closeOverlay(props().overlay);
        cx.notify();
      }
    });
  }

  restartDaemon(cx, closeMenu = false) {
    if (this.busy) return;
    this.busy = "Restarting…";
    cx.notify();
    cx.spawn(async cx => {
      try {
        await exec(this.bin, ["stop"], { timeout: 8000 }).catch(() => {});
        await new Promise(r => setTimeout(r, 800));
        await this.spawnDaemon();
        const res = await exec(this.bin, ["status"], { timeout: 5000 });
        this.setState(parseStatus(res));
      } catch (e) {
        this.setState({ ...this.getState(), error: String(e?.message ?? e) });
      } finally {
        this.busy = null;
        if (closeMenu && props()?.overlay) closeOverlay(props().overlay);
        cx.notify();
      }
    });
  }

  sendTest(cx, closeMenu = false) {
    if (this.busy) return;
    this.busy = "Sending…";
    cx.notify();
    cx.spawn(async cx => {
      try {
        await exec(this.bin, ["send-test"], { timeout: 10000 });
      } catch {}
      this.busy = null;
      if (closeMenu && props()?.overlay) closeOverlay(props().overlay);
      cx.notify();
    });
  }

  statusDot(t, st) {
    const dot = div().size(7).rounded_full().flex_none();
    if (this.busy) return dot.bg(t.working);
    if (st.error) return dot.bg(t.blocked);
    if (st.running) return dot.bg(t.done);
    return dot.border(1.5).border_color(t.idle ?? t.dim);
  }

  menuItem(t, id, label, onClick, rightEl = null) {
    return h_flex().id(id).h(30).px(8).gap(8).rounded(7).items_center().cursor_pointer()
      .text_color(t.foreground).hover(el => el.bg(t.hover))
      .on_click(onClick)
      .child(div().flex_1().truncate().child(label))
      .when(Boolean(rightEl), el => el.child(rightEl));
  }

  renderMenu(t) {
    const st = this.getState();
    const autoOn = autoStartEnabled();
    const summary = this.busy
      ? this.busy
      : st.running
        ? `Running${st.pid ? ` (pid ${st.pid})` : ""}${st.agents !== null ? ` · ${st.agents} agents` : ""}`
        : st.notConfigured
          ? "Not configured (run setup)"
          : st.error
            ? "Error: binary unreachable"
            : "Stopped";

    return v_flex().w_full().p(5).bg(t.popover).text_size(12.5)
      .child(h_flex().px(8).pt(4).pb(6).gap(7).items_center()
        .child(this.statusDot(t, st))
        .child(div().flex_1().min_w(0).truncate().text_size(11.5).text_color(t.dim).child(summary)))
      .child(div().h(1).mx(8).my(3).bg(t.border))
      .when(!st.running, el => el.child(
        this.menuItem(t, "tg-start", "Start daemon", (_e, cx) => this.startDaemon(cx, true))
      ))
      .when(st.running, el => el
        .child(this.menuItem(t, "tg-restart", "Restart daemon", (_e, cx) => this.restartDaemon(cx, true)))
        .child(this.menuItem(t, "tg-stop", "Stop daemon", (_e, cx) => this.stopDaemon(cx, true)))
      )
      .child(this.menuItem(t, "tg-test", "Send test message", (_e, cx) => this.sendTest(cx, true)))
      .child(div().h(1).mx(8).my(4).bg(t.border))
      .child(this.menuItem(
        t,
        "tg-autostart",
        "Auto-start with Herdr",
        () => setShared(AUTO_START_KEY, !autoOn),
        autoOn ? icon("check", 14).text_color(t.foreground) : null
      ));
  }

  render() {
    const t = theme();
    if (this.isMenu) return this.renderMenu(t);

    const st = this.getState();
    const width = findNode(layout(), SIDEBAR_ID)?.size?.px ?? DEFAULT_SIDEBAR_WIDTH;
    const narrow = width < 160;

    const openMenu = () => openOverlay({
      mod: "herdr-telegram",
      kind: "popup",
      width: 230,
      height: st.running ? 205 : 175,
      props: { menu: true, bin: this.bin },
    });

    const badge = this.busy
      ? this.busy
      : st.running
        ? (st.agents !== null ? `${st.agents} agents` : "On")
        : st.notConfigured
          ? "Setup"
          : "Off";

    const tip = st.running
      ? `Telegram Bridge: Running (${st.agents ?? 0} agents)`
      : `Telegram Bridge: ${badge}`;

    if (narrow) {
      return h_flex().size_full().items_center().justify_center()
        .child(h_flex().id("herdr-tg-rail").size(26).rounded(6).items_center().justify_center()
          .hover(s => s.bg(t.hover)).cursor_pointer().tooltip(tip).on_click(openMenu)
          .child(this.statusDot(t, st)));
    }

    return h_flex().size_full().px(8).items_center()
      .child(h_flex().id("herdr-tg-bar").w_full().h(26).px(8).gap(7).rounded(7).items_center()
        .hover(s => s.bg(t.hover)).cursor_pointer().tooltip(tip).on_click(openMenu)
        .child(this.statusDot(t, st))
        .child(div().flex_1().min_w(0).truncate().text_size(12).text_color(st.running ? t.foreground : t.muted).child("Telegram"))
        .child(div().flex_none().text_size(11).text_color(t.dim).child(badge)));
  }
}
