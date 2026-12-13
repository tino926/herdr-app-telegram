// Herdr App mod for herdr-app-telegram:
// - Auto-starts the Telegram bridge daemon via `hc` when Herdr opens (configurable).
// - Shows a compact live status row in the sidebar (and dot in narrow rail).
// - Opens a popup menu that delegates actions to the persistent sidebar instance.

import { View, div, svg } from "gpui-kit";
import { h_flex, v_flex } from "gpui-base";
import {
  checking, closeOverlay, exec, hc, layout, nextCommand, notify,
  openOverlay, props, run, setShared, shared, theme, window,
} from "herdr";

const AUTO_START_KEY = "herdr-telegram.autoStart";
const STATE_KEY = "herdr-telegram.state";
const SIDEBAR_ID = "sidebar";
const DEFAULT_SIDEBAR_WIDTH = 268;
const POLL_MS = 30000;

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
    error: null,
  };
}

function stateEqual(a, b) {
  return Boolean(a?.running) === Boolean(b?.running)
    && (a?.pid ?? null) === (b?.pid ?? null)
    && (a?.agents ?? null) === (b?.agents ?? null)
    && (a?.telegram ?? null) === (b?.telegram ?? null)
    && Boolean(a?.notConfigured) === Boolean(b?.notConfigured)
    && (a?.error ?? null) === (b?.error ?? null)
    && (a?.busy ?? null) === (b?.busy ?? null);
}

export default class HerdrTelegram extends View {
  init(_props, cx) {
    const opts = props() ?? {};
    this.isMenu = Boolean(opts.menu);
    this.bin = opts.bin || "herdr-app-tg";
    this.refreshing = false;
    this.autoTried = false;

    if (checking() || this.isMenu) return;

    this.refresh(cx, true);
    cx.timer.every(POLL_MS, cx => {
      if (window()?.visible && !this.refreshing && !this.getState().busy) {
        this.refresh(cx, false);
      }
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
    return shared(STATE_KEY) ?? {
      running: false, pid: null, agents: null, telegram: null,
      notConfigured: false, error: null, busy: null,
    };
  }

  // Only write shared state when a visible field actually changed so we never
  // trigger unnecessary window-wide mod re-renders or shared.json disk writes.
  setState(next) {
    const cur = this.getState();
    const merged = {
      running: Boolean(next.running),
      pid: next.pid ?? null,
      agents: next.agents ?? null,
      telegram: next.telegram ?? null,
      notConfigured: Boolean(next.notConfigured),
      error: next.error ?? null,
      busy: next.busy ?? null,
    };
    if (!stateEqual(cur, merged)) {
      setShared(STATE_KEY, merged);
    }
  }

  handleCommand(cmd, cx) {
    if (cmd === "start") this.startDaemon(cx);
    else if (cmd === "stop") this.stopDaemon(cx);
    else if (cmd === "restart") this.restartDaemon(cx);
    else if (cmd === "send-test") this.sendTest(cx);
  }

  refresh(cx, allowAutoStart) {
    if (this.refreshing) return;
    this.refreshing = true;
    cx.spawn(async cx => {
      try {
        const res = await exec(this.bin, ["status"], { timeout: 5000 });
        const st = parseStatus(res);
        this.setState(st);
        if (allowAutoStart && !this.autoTried && !st.running && !st.notConfigured && autoStartEnabled()) {
          this.autoTried = true;
          this.setState({ ...st, busy: "Starting…" });
          await this.spawnDaemon(cx);
          const after = await exec(this.bin, ["status"], { timeout: 5000 });
          this.setState(parseStatus(after));
        }
      } catch (e) {
        this.setState({
          ...this.getState(),
          running: false,
          busy: null,
          error: String(e?.message ?? e),
        });
      } finally {
        this.refreshing = false;
      }
    });
  }

  async spawnDaemon(cx) {
    await hc(["run", "--bg", "--outlive-parent", "--name", "herdr-app-tg", "--", this.bin, "daemon"]);
    await cx.sleep(2500);
  }

  startDaemon(cx) {
    if (this.getState().busy) return;
    this.setState({ ...this.getState(), busy: "Starting…" });
    cx.spawn(async cx => {
      try {
        await this.spawnDaemon(cx);
        const res = await exec(this.bin, ["status"], { timeout: 5000 });
        this.setState(parseStatus(res));
      } catch (e) {
        this.setState({ ...this.getState(), running: false, busy: null, error: String(e?.message ?? e) });
      }
    });
  }

  stopDaemon(cx) {
    if (this.getState().busy) return;
    this.setState({ ...this.getState(), busy: "Stopping…" });
    cx.spawn(async cx => {
      try {
        await exec(this.bin, ["stop"], { timeout: 8000 });
        const res = await exec(this.bin, ["status"], { timeout: 5000 });
        this.setState(parseStatus(res));
      } catch (e) {
        this.setState({ ...this.getState(), busy: null, error: String(e?.message ?? e) });
      }
    });
  }

  restartDaemon(cx) {
    if (this.getState().busy) return;
    this.setState({ ...this.getState(), busy: "Restarting…" });
    cx.spawn(async cx => {
      try {
        await exec(this.bin, ["stop"], { timeout: 8000 }).catch(() => {});
        await cx.sleep(800);
        await this.spawnDaemon(cx);
        const res = await exec(this.bin, ["status"], { timeout: 5000 });
        this.setState(parseStatus(res));
      } catch (e) {
        this.setState({ ...this.getState(), busy: null, error: String(e?.message ?? e) });
      }
    });
  }

  sendTest(cx) {
    if (this.getState().busy) return;
    this.setState({ ...this.getState(), busy: "Sending…" });
    cx.spawn(async cx => {
      try {
        const res = await exec(this.bin, ["send-test"], { timeout: 10000 });
        if (res?.code === 0) {
          notify({ title: "Telegram Bridge", body: "Test message sent.", level: "info" });
        } else {
          notify({ title: "Telegram Bridge", body: (res?.stderr || res?.stdout || "Send test failed").trim(), level: "error" });
        }
      } catch (e) {
        notify({ title: "Telegram Bridge", body: String(e?.message ?? e), level: "error" });
      } finally {
        this.setState({ ...this.getState(), busy: null });
      }
    });
  }

  statusDot(t, st) {
    const dot = div().size(7).rounded_full().flex_none();
    if (st.busy) return dot.bg(t.working);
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
    const summary = st.busy
      ? st.busy
      : st.running
        ? `Running${st.pid ? ` (pid ${st.pid})` : ""}${st.agents !== null ? ` · ${st.agents} agents` : ""}`
        : st.notConfigured
          ? "Not configured (run setup)"
          : st.error
            ? "Error: binary unreachable"
            : "Stopped";

    // Delegate lifecycle commands to the persistent sidebar view so dismissing
    // this popup never cancels an in-flight stop/start/restart task.
    const fire = cmd => () => {
      if (props()?.overlay) closeOverlay(props().overlay);
      run(`herdr-telegram.${cmd}`);
    };

    return v_flex().w_full().p(5).bg(t.popover).text_size(12.5)
      .child(h_flex().px(8).pt(4).pb(6).gap(7).items_center()
        .child(this.statusDot(t, st))
        .child(div().flex_1().min_w(0).truncate().text_size(11.5).text_color(t.dim).child(summary)))
      .child(div().h(1).mx(8).my(3).bg(t.border))
      .when(!st.running, el => el.child(
        this.menuItem(t, "tg-start", "Start daemon", fire("start"))
      ))
      .when(st.running, el => el
        .child(this.menuItem(t, "tg-restart", "Restart daemon", fire("restart")))
        .child(this.menuItem(t, "tg-stop", "Stop daemon", fire("stop")))
      )
      .child(this.menuItem(t, "tg-test", "Send test message", fire("send-test")))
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

    const badge = st.busy
      ? st.busy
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
