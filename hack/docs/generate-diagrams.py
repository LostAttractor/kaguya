#!/usr/bin/env python3
# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>
"""Generate transparent light & dark architectural SVGs for Kaguya documentation.

Usage:
    python3 hack/docs/generate-diagrams.py
"""

from __future__ import annotations

import html
from pathlib import Path
from typing import Iterable

REPO_ROOT = Path(__file__).resolve().parents[2]
OUT_DIR = REPO_ROOT / "docs" / "assets"

FONT_SANS = "-apple-system, BlinkMacSystemFont, 'Segoe UI', 'Inter', 'Helvetica Neue', Arial, sans-serif"
FONT_MONO = "'JetBrains Mono', ui-monospace, 'SFMono-Regular', Menlo, Monaco, Consolas, monospace"

THEMES = {
    "light": {
        "ink": "#0f172a",
        "ink_sub": "#334155",
        "muted": "#64748b",
        "border": "#cbd5e1",
        "border_strong": "#94a3b8",
        "card_bg": "#ffffff",
        "zone_bg": "#64748b",
        "zone_bg_op": "0.045",
        "zone_stroke": "#94a3b8",
        "zone_stroke_op": "0.50",
        "pill_bg": "#f1f5f9",
        "pill_stroke": "#cbd5e1",
        "label_bg": "#ffffff",
        "label_bg_op": "0.96",
        "label_stroke": "#cbd5e1",
        "blue": ("#2563eb", "#2563eb", "0.055", "#1d4ed8", "#2563eb", "0.11"),
        "violet": ("#7c3aed", "#7c3aed", "0.055", "#6d28d9", "#7c3aed", "0.11"),
        "emerald": ("#059669", "#059669", "0.06", "#047857", "#059669", "0.12"),
        "amber": ("#d97706", "#d97706", "0.06", "#b45309", "#d97706", "0.12"),
        "cyan": ("#0891b2", "#0891b2", "0.06", "#0e7490", "#0891b2", "0.12"),
        "rose": ("#e11d48", "#e11d48", "0.055", "#be123c", "#e11d48", "0.11"),
        "slate": ("#64748b", "#64748b", "0.035", "#334155", "#64748b", "0.10"),
        "arrow_default": "#475569",
    },
    "dark": {
        "ink": "#f1f5f9",
        "ink_sub": "#cbd5e1",
        "muted": "#94a3b8",
        "border": "#334155",
        "border_strong": "#475569",
        "card_bg": "#161b22",
        "zone_bg": "#94a3b8",
        "zone_bg_op": "0.065",
        "zone_stroke": "#475569",
        "zone_stroke_op": "0.65",
        "pill_bg": "#21262d",
        "pill_stroke": "#30363d",
        "label_bg": "#0d1117",
        "label_bg_op": "0.96",
        "label_stroke": "#30363d",
        "blue": ("#60a5fa", "#3b82f6", "0.13", "#93c5fd", "#3b82f6", "0.22"),
        "violet": ("#a78bfa", "#8b5cf6", "0.13", "#c4b5fd", "#8b5cf6", "0.22"),
        "emerald": ("#34d399", "#10b981", "0.13", "#6ee7b7", "#10b981", "0.22"),
        "amber": ("#fbbf24", "#f59e0b", "0.12", "#fcd34d", "#f59e0b", "0.20"),
        "cyan": ("#22d3ee", "#06b6d4", "0.12", "#67e8f9", "#06b6d4", "0.20"),
        "rose": ("#fb7185", "#f43f5e", "0.13", "#fda4af", "#f43f5e", "0.22"),
        "slate": ("#64748b", "#94a3b8", "0.075", "#cbd5e1", "#94a3b8", "0.16"),
        "arrow_default": "#94a3b8",
    },
}

ICONS = {
    "laptop": '<path d="M3 19h18"/><path d="M5 6h14a1 1 0 0 1 1 1v8a1 1 0 0 1 -1 1h-14a1 1 0 0 1 -1 -1v-8a1 1 0 0 1 1 -1z"/>',
    "cpu": '<rect x="5" y="5" width="14" height="14" rx="2"/><rect x="9" y="9" width="6" height="6" rx="1"/><path d="M9 2v3M15 2v3M9 19v3M15 19v3M2 9h3M2 15h3M19 9h3M19 15h3"/>',
    "bolt": '<path d="M13 3v7h6l-8 11v-7h-6l8 -11z"/>',
    "db": '<ellipse cx="12" cy="6" rx="7" ry="3"/><path d="M5 6v6c0 1.66 3.13 3 7 3s7 -1.34 7 -3v-6"/><path d="M5 12v6c0 1.66 3.13 3 7 3s7 -1.34 7 -3v-6"/>',
    "network": '<circle cx="12" cy="12" r="9"/><path d="M3.6 9h16.8M3.6 15h16.8"/><path d="M11.5 3a17 17 0 0 0 0 18M12.5 3a17 17 0 0 1 0 18"/>',
    "shield": '<path d="M12 3l8 3v6c0 5 -3.5 7.5 -8 9c-4.5 -1.5 -8 -4 -8 -9v-6l8 -3z"/><path d="M9.5 12l1.8 1.8l3.7 -3.8"/>',
    "lock": '<rect x="5" y="11" width="14" height="10" rx="2"/><path d="M8 11v-4a4 4 0 0 1 8 0v4"/><circle cx="12" cy="16" r="1"/>',
    "dns": '<circle cx="12" cy="12" r="3"/><path d="M12 2v4M12 18v4M4.93 4.93l2.83 2.83M16.24 16.24l2.83 2.83M2 12h4M18 12h4M4.93 19.07l2.83 -2.83M16.24 7.76l2.83 -2.83"/>',
    "eye": '<path d="M2 12s3.5 -6 10 -6s10 6 10 6s-3.5 6 -10 6s-10 -6 -10 -6z"/><circle cx="12" cy="12" r="2.5"/>',
    "cloud": '<path d="M7 18h10a4 4 0 0 0 .8 -7.92a5.5 5.5 0 0 0 -10.6 -1.48a4 4 0 0 0 -.2 9.4z"/>',
    "code": '<path d="M8 9l-4 3l4 3M16 9l4 3l-4 3M13.5 6l-3 12"/>',
    "swap": '<path d="M4 9h14l-3.5 -3.5M20 15h-14l3.5 3.5"/>',
    "filter": '<path d="M4 5h16l-6 7v6l-4 -2v-4l-6 -7z"/>',
    "check": '<circle cx="12" cy="12" r="9"/><path d="M8.5 12.2l2.3 2.3l4.7 -4.8"/>',
    "terminal": '<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M7 10l3 2.5l-3 2.5M12.5 15h4.5"/>',
    "ban": '<circle cx="12" cy="12" r="9"/><path d="M5.7 5.7l12.6 12.6"/>',
    "key": '<circle cx="8" cy="15" r="4"/><path d="M11 12l8.5 -8.5M16 7l2.5 2.5M18 5l2.5 2.5"/>',
    "layers": '<path d="M12 4l9 4.5l-9 4.5l-9 -4.5z"/><path d="M3 13l9 4.5l9 -4.5"/><path d="M3 17.5l9 4.5l9 -4.5"/>',
    "refresh": '<path d="M20 11a8 8 0 0 0 -14.5 -3.5M4 4v4h4"/><path d="M4 13a8 8 0 0 0 14.5 3.5M20 20v-4h-4"/>',
    "alert": '<path d="M12 3l9 16h-18z"/><path d="M12 9v4M12 16.5v.5"/>',
    "activity": '<path d="M3 12h4l3 -7l4 14l3 -7h4"/>',
    "server": '<rect x="3" y="4" width="18" height="7" rx="2"/><rect x="3" y="13" width="18" height="7" rx="2"/><circle cx="7" cy="7.5" r="0.8"/><circle cx="7" cy="16.5" r="0.8"/>',
    "users": '<circle cx="9" cy="8" r="3"/><path d="M3 19v-1a4 4 0 0 1 4 -4h4a4 4 0 0 1 4 4v1"/><circle cx="16.5" cy="9" r="2.2"/><path d="M16.5 14a3.5 3.5 0 0 1 4.5 3.4v1.6"/>',
    "package": '<path d="M12 3l8 4.5v9l-8 4.5l-8 -4.5v-9z"/><path d="M12 12l8 -4.5M12 12v9M12 12l-8 -4.5"/>',
}


def esc(s: str) -> str:
    return html.escape(s, quote=True)


class SvgCanvas:
    def __init__(self, slug: str, theme_name: str, width: int, height: int, title: str, desc: str) -> None:
        self.slug = f"{slug}-dark" if theme_name == "dark" else slug
        self.theme_name = theme_name
        self.t = THEMES[theme_name]
        self.w = width
        self.h = height
        self.title = title
        self.desc = desc
        self.zones: list[str] = []
        self.edges: list[str] = []
        self.nodes: list[str] = []
        self.labels: list[str] = []
        self.footer: list[str] = []

    def _color(self, tone: str) -> tuple[str, str, str, str, str, str]:
        return self.t[tone]

    def _marker_id(self, tone: str) -> str:
        return f"{self.slug}-arr-{tone}"

    def add_zone(
        self,
        x: int,
        y: int,
        w: int,
        h: int,
        label: str,
        tone: str = "slate",
        dashed: bool = False,
        sublabel: str | None = None,
    ) -> None:
        t = self.t
        if tone == "slate":
            stroke = t["zone_stroke"]
            stroke_op = t["zone_stroke_op"]
            fill = t["zone_bg"]
            fill_op = t["zone_bg_op"]
            txt = t["muted"]
            dot = t["border_strong"]
        else:
            stroke, fill, _, txt, _, _ = self._color(tone)
            stroke_op = "0.38" if self.theme_name == "light" else "0.48"
            fill_op = "0.032" if self.theme_name == "light" else "0.065"
            dot = stroke
        dash_attr = ' stroke-dasharray="5,4"' if dashed else ""
        parts = [
            f'<rect x="{x}" y="{y}" width="{w}" height="{h}" rx="10" fill="{fill}" fill-opacity="{fill_op}" stroke="{stroke}" stroke-opacity="{stroke_op}" stroke-width="1.15"{dash_attr}/>',
            f'<circle cx="{x + 14}" cy="{y + 16}" r="3" fill="{dot}"/>',
            f'<text x="{x + 23}" y="{y + 19.5}" fill="{txt}" font-size="10" font-weight="700" font-family="{FONT_MONO}" letter-spacing="0.07em">{esc(label)}</text>',
        ]
        if sublabel:
            parts.append(
                f'<text x="{x + w - 12}" y="{y + 19.5}" fill="{t["muted"]}" font-size="9.5" font-family="{FONT_MONO}" text-anchor="end">{esc(sublabel)}</text>'
            )
        self.zones.append("\n  ".join(parts))

    def add_card(
        self,
        x: int,
        y: int,
        w: int,
        h: int,
        title: str,
        lines: Iterable[str],
        tone: str = "slate",
        tag: str | None = None,
        icon: str | None = None,
        accent_bar: bool = True,
        pills: Iterable[str] = (),
        line_gap: int = 16,
    ) -> None:
        t = self.t
        stroke, tint, tint_op, accent_txt, badge_bg, badge_op = self._color(tone)
        border_col = stroke if tone != "slate" else t["border"]
        border_w = "1.35" if tone != "slate" else "1.1"
        parts = [
            f'<rect x="{x}" y="{y}" width="{w}" height="{h}" rx="8" fill="{t["card_bg"]}"/>',
            f'<rect x="{x}" y="{y}" width="{w}" height="{h}" rx="8" fill="{tint}" fill-opacity="{tint_op}" stroke="{border_col}" stroke-width="{border_w}"/>',
        ]
        if accent_bar and tone != "slate":
            parts.append(
                f'<rect x="{x + 0.8}" y="{y + 10}" width="3.2" height="{h - 20}" rx="1.6" fill="{stroke}"/>'
            )

        pad_x = x + (14 if (accent_bar and tone != "slate") else 12)
        title_y = y + 23
        if icon and icon in ICONS:
            icon_col = accent_txt if tone != "slate" else t["ink_sub"]
            parts.append(
                f'<g aria-hidden="true" transform="translate({pad_x},{y + 10.5}) scale(0.68)" fill="none" stroke="{icon_col}" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">{ICONS[icon]}</g>'
            )
            title_x = pad_x + 21
        else:
            title_x = pad_x

        parts.append(
            f'<text x="{title_x}" y="{title_y}" fill="{t["ink"]}" font-size="12.2" font-weight="650" font-family="{FONT_SANS}">{esc(title)}</text>'
        )

        if tag:
            tag_w = max(32, len(tag) * 6.2 + 12)
            tag_x = x + w - tag_w - 10
            tag_col = accent_txt if tone != "slate" else t["muted"]
            parts.append(
                f'<rect x="{tag_x:.1f}" y="{y + 10}" width="{tag_w:.1f}" height="17" rx="4" fill="{badge_bg}" fill-opacity="{badge_op}"/>'
            )
            parts.append(
                f'<text x="{tag_x + tag_w / 2:.1f}" y="{y + 21.5}" fill="{tag_col}" font-size="8.8" font-weight="600" font-family="{FONT_MONO}" text-anchor="middle">{esc(tag)}</text>'
            )

        parts.append(
            f'<line x1="{x + 12}" y1="{y + 33}" x2="{x + w - 12}" y2="{y + 33}" stroke="{t["border"]}" stroke-opacity="0.55" stroke-width="0.8"/>'
        )

        cur_y = y + 49
        for line in lines:
            if line == "---":
                parts.append(
                    f'<line x1="{pad_x}" y1="{cur_y - 7}" x2="{x + w - 12}" y2="{cur_y - 7}" stroke="{t["border"]}" stroke-opacity="0.45" stroke-width="0.8" stroke-dasharray="3,3"/>'
                )
                cur_y += 6
                continue
            if line.startswith("mono:"):
                txt = line[5:]
                parts.append(
                    f'<text x="{pad_x}" y="{cur_y}" fill="{t["muted"]}" font-size="9.6" font-family="{FONT_MONO}">{esc(txt)}</text>'
                )
            elif line.startswith("accent:"):
                txt = line[7:]
                parts.append(
                    f'<text x="{pad_x}" y="{cur_y}" fill="{accent_txt}" font-size="10" font-weight="650" font-family="{FONT_MONO}">{esc(txt)}</text>'
                )
            elif line.startswith("bold:"):
                txt = line[5:]
                parts.append(
                    f'<text x="{pad_x}" y="{cur_y}" fill="{t["ink"]}" font-size="10.6" font-weight="600" font-family="{FONT_SANS}">{esc(txt)}</text>'
                )
            else:
                parts.append(
                    f'<text x="{pad_x}" y="{cur_y}" fill="{t["ink_sub"]}" font-size="10.4" font-family="{FONT_SANS}">{esc(line)}</text>'
                )
            cur_y += line_gap

        pill_list = list(pills)
        if pill_list:
            px = float(pad_x)
            py = y + h - 25
            for p in pill_list:
                pw = len(p) * 5.7 + 12
                parts.append(
                    f'<rect x="{px:.1f}" y="{py}" width="{pw:.1f}" height="17" rx="4" fill="{t["pill_bg"]}" stroke="{t["pill_stroke"]}" stroke-width="0.8"/>'
                )
                parts.append(
                    f'<text x="{px + pw / 2:.1f}" y="{py + 11.5}" fill="{t["ink_sub"]}" font-size="8.8" font-family="{FONT_MONO}" text-anchor="middle">{esc(p)}</text>'
                )
                px += pw + 6

        self.nodes.append("\n  ".join(parts))

    def add_badge_node(
        self,
        x: int,
        y: int,
        w: int,
        h: int,
        title: str,
        subtitle: str,
        tone: str = "slate",
        icon: str | None = None,
    ) -> None:
        t = self.t
        stroke, tint, tint_op, accent_txt, _, _ = self._color(tone)
        parts = [
            f'<rect x="{x}" y="{y}" width="{w}" height="{h}" rx="8" fill="{t["card_bg"]}"/>',
            f'<rect x="{x}" y="{y}" width="{w}" height="{h}" rx="8" fill="{tint}" fill-opacity="{tint_op}" stroke="{stroke}" stroke-width="1.3"/>',
            f'<rect x="{x + 0.8}" y="{y + 8}" width="3.2" height="{h - 16}" rx="1.6" fill="{stroke}"/>',
        ]
        cx = x + 14
        if icon and icon in ICONS:
            parts.append(
                f'<g aria-hidden="true" transform="translate({cx},{y + (h - 16) / 2:.1f}) scale(0.68)" fill="none" stroke="{accent_txt}" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">{ICONS[icon]}</g>'
            )
            tx = cx + 22
        else:
            tx = cx
        parts.append(
            f'<text x="{tx}" y="{y + h / 2 - 2:.1f}" fill="{t["ink"]}" font-size="11.5" font-weight="650" font-family="{FONT_SANS}">{esc(title)}</text>'
        )
        parts.append(
            f'<text x="{tx}" y="{y + h / 2 + 12:.1f}" fill="{t["muted"]}" font-size="9.4" font-family="{FONT_MONO}">{esc(subtitle)}</text>'
        )
        self.nodes.append("\n  ".join(parts))

    def add_path(
        self,
        d: str,
        tone: str = "default",
        dashed: bool = False,
        width: float = 1.65,
        arrow: bool = True,
        arrow_start: bool = False,
    ) -> None:
        color = self.t["arrow_default"] if tone == "default" else self._color(tone)[0]
        dash_attr = ' stroke-dasharray="5,4"' if dashed else ""
        end_attr = f' marker-end="url(#{self._marker_id(tone)})"' if arrow else ""
        start_attr = f' marker-start="url(#{self._marker_id(tone)})"' if arrow_start else ""
        self.edges.append(
            f'<path d="{d}" fill="none" stroke="{color}" stroke-width="{width}" stroke-linecap="round" stroke-linejoin="round"{dash_attr}{start_attr}{end_attr}/>'
        )

    def add_edge_label(
        self,
        cx: float,
        cy: float,
        text: str,
        tone: str = "default",
        align: str = "middle",
    ) -> None:
        t = self.t
        color = t["ink_sub"] if tone == "default" else self._color(tone)[3]
        border = t["label_stroke"] if tone == "default" else self._color(tone)[0]
        border_op = "0.9" if tone == "default" else "0.42"
        w = len(text) * 5.7 + 14
        h = 18
        if align == "middle":
            rx = cx - w / 2
            tx = cx
        elif align == "start":
            rx = cx
            tx = cx + w / 2
        else:
            rx = cx - w
            tx = cx - w / 2
        ry = cy - h / 2
        self.labels.append(
            f'<rect x="{rx:.1f}" y="{ry:.1f}" width="{w:.1f}" height="{h}" rx="9" fill="{t["label_bg"]}" fill-opacity="{t["label_bg_op"]}" stroke="{border}" stroke-opacity="{border_op}" stroke-width="0.9"/>\n'
            f'  <text x="{tx:.1f}" y="{cy + 3.2:.1f}" fill="{color}" font-size="9" font-weight="650" font-family="{FONT_MONO}" text-anchor="middle">{esc(text)}</text>'
        )

    def add_legend(self, y: int, items: list[tuple[str, str, str]]) -> None:
        t = self.t
        parts = [
            f'<line x1="18" y1="{y - 16}" x2="{self.w - 18}" y2="{y - 16}" stroke="{t["border"]}" stroke-opacity="0.55" stroke-width="1"/>'
        ]
        x = 22.0
        for kind, tone, label in items:
            col = t["arrow_default"] if tone == "default" else self._color(tone)[0]
            if kind == "box":
                _, tint, tint_op, _, _, _ = self._color(tone)
                parts.append(
                    f'<rect x="{x:.1f}" y="{y - 6}" width="14" height="12" rx="3" fill="{t["card_bg"]}"/>'
                )
                parts.append(
                    f'<rect x="{x:.1f}" y="{y - 6}" width="14" height="12" rx="3" fill="{tint}" fill-opacity="{tint_op}" stroke="{col}" stroke-width="1.3"/>'
                )
                x += 20
            elif kind == "dashed":
                parts.append(
                    f'<line x1="{x:.1f}" y1="{y}" x2="{x + 22:.1f}" y2="{y}" stroke="{col}" stroke-width="1.6" stroke-dasharray="4,3"/>'
                )
                x += 28
            else:
                parts.append(
                    f'<line x1="{x:.1f}" y1="{y}" x2="{x + 22:.1f}" y2="{y}" stroke="{col}" stroke-width="1.8" marker-end="url(#{self._marker_id(tone)})"/>'
                )
                x += 28
            parts.append(
                f'<text x="{x:.1f}" y="{y + 3.5}" fill="{t["muted"]}" font-size="10.2" font-family="{FONT_SANS}">{esc(label)}</text>'
            )
            x += len(label) * 6.0 + 26
        self.footer.append("\n  ".join(parts))

    def render(self) -> str:
        tones = ["default", "blue", "violet", "emerald", "amber", "cyan", "rose", "slate"]
        markers = []
        for tone in tones:
            col = self.t["arrow_default"] if tone == "default" else self._color(tone)[0]
            markers.append(
                f'<marker id="{self._marker_id(tone)}" viewBox="0 0 10 10" refX="8.5" refY="5" markerWidth="6.5" markerHeight="6.5" orient="auto-start-reverse">'
                f'<path d="M 1 1.5 L 8.5 5 L 1 8.5 z" fill="{col}"/></marker>'
            )
        defs = "\n    ".join(markers)
        body_sections = [
            "  <!-- Zones -->\n  " + "\n  ".join(self.zones),
            "  <!-- Edges -->\n  " + "\n  ".join(self.edges),
            "  <!-- Nodes -->\n  " + "\n  ".join(self.nodes),
            "  <!-- Edge Labels -->\n  " + "\n  ".join(self.labels),
            "  <!-- Legend -->\n  " + "\n  ".join(self.footer),
        ]
        return (
            '<?xml version="1.0" encoding="UTF-8"?>\n'
            f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {self.w} {self.h}" width="{self.w}" height="{self.h}" '
            f'role="img" aria-labelledby="{self.slug}-title {self.slug}-desc" id="{self.slug}-root">\n'
            f'  <title id="{self.slug}-title">{esc(self.title)}</title>\n'
            f'  <desc id="{self.slug}-desc">{esc(self.desc)}</desc>\n'
            '  <defs>\n'
            f'    {defs}\n'
            '  </defs>\n'
            + "\n".join(body_sections)
            + "\n</svg>\n"
        )


def build_data_plane(theme: str) -> str:
    c = SvgCanvas(
        "data-plane",
        theme,
        1240,
        626,
        "Kaguya eBPF Data Plane & Userspace Control Plane Architecture",
        "Shows LAN and host traffic entering Linux 6.13+ TCX eBPF hooks, taking the kernel direct fast path or splicing over kaguyans Netkit/SK_LOOKUP into the userspace proxy & opt-in L7 MITM engine, plaintext port-53 DNS chain & DomainRegistry, and Moon observability.",
    )

    c.add_zone(16, 16, 204, 560, "TRAFFIC SOURCES", "slate", dashed=True)
    c.add_zone(246, 16, 356, 560, "LINUX 6.13+ KERNEL", "blue", sublabel="eBPF + kaguyans")
    c.add_zone(636, 132, 356, 444, "USERSPACE CONTROL PLANE", "violet", sublabel="zero-drop reload")
    c.add_zone(1022, 16, 202, 560, "EGRESS", "slate", dashed=True)

    c.add_card(
        28, 74, 180, 126,
        "LAN Devices",
        ["Phones, TVs, LAN hosts", "Preserves L2 MAC &", "bridge port FDB origin"],
        tone="slate", tag="L2/L3", icon="laptop", pills=["lan_interface", "br-lan"],
    )
    c.add_card(
        28, 224, 180, 138,
        "Host Processes",
        ["cgroup v2 sock hooks", "tag PID & pname", "Own sockets exempt via", "mono:SO_MARK + daemon_id"],
        tone="slate", tag="LOCAL", icon="cpu", pills=["wan_interface"],
    )

    c.add_card(
        262, 62, 324, 144,
        "TCX eBPF Datapath",
        [
            "Compiled policy bytecode in order:",
            "accent:dnat → must/bump → MITM → route",
            "Direct & block verdicts stay 100%",
            "inside the Linux kernel stack",
        ],
        tone="blue", tag="KERNEL", icon="bolt", pills=["TCX ingress/egress", "cgroup v2"],
    )
    c.add_card(
        290, 246, 296, 126,
        "Private Netns Handoff",
        [
            "Netkit L2 pair (veth fallback):",
            "mono:kaguya0 ↔ kaguya0peer (kaguyans)",
            "SK_LOOKUP steers TCP/UDP to listener",
        ],
        tone="blue", tag="kaguyans", icon="swap", pills=["fwmark 0x08000000", "no host nftables"],
    )
    c.add_card(
        262, 412, 324, 148,
        "Pinned eBPF Maps",
        [
            "mono:domain_routing_map (real IP / domain)",
            "mono:daemon_identity_map (loop guard)",
            "mono:mac_client_set · flow_ringbuf",
            "Pinned under /sys/fs/bpf/kaguya",
        ],
        tone="amber", tag="BPF MAPS", icon="db", pills=["WAL restore", "survives execve"],
    )

    c.add_card(
        650, 166, 326, 138,
        "Userspace Proxy & Opt-In L7 MITM",
        [
            "L4 proxy relay: TCP & full-cone/sym UDP",
            "Sniff TLS SNI / HTTP Host / QUIC cross-verify",
            "Opt-in L7 MITM: HTTP/1.1 · H2 · H3 (leaf CA)",
            "Go Plugin SDK + Surge .sgmodule",
        ],
        tone="violet", tag="L4 / L7", icon="shield", pills=["membuffer.Budget", "QuickJS/Node"],
    )
    c.add_card(
        650, 326, 326, 128,
        "DNS Chain & DomainRegistry",
        [
            "Plaintext :53: dns-cache → surge → router",
            "Upstream: UDP/TCP · DoH / DoT / DoQ / DoH3",
            "Real A/AAAA answers (no Fake-IP) → WAL",
        ],
        tone="amber", tag="NO FAKE-IP", icon="dns", pills=["domain-registry.{base,journal}"],
    )
    c.add_card(
        650, 474, 326, 88,
        "Moon & Pancake Observability",
        ["Rings: Flows · DNS · L7 · Keylog"],
        tone="cyan", tag="OBSERVE", icon="eye", pills=["Pancake Web", "observe ui", "HAR", "explain"],
    )

    c.add_card(
        1034, 48, 178, 108,
        "Direct Internet",
        ["Native kernel forward", "Wire-speed throughput"],
        tone="emerald", icon="network", pills=["zero userspace copy"],
    )
    c.add_badge_node(
        1034, 172, 178, 52,
        "Block / Drop", "Dropped in TCX eBPF", tone="rose", icon="ban",
    )
    c.add_card(
        1034, 246, 178, 146,
        "Proxy & Origins",
        ["VLESS · TUIC · Hysteria2", "Shadowsocks · VMess · …", "Host netns dialed with", "mono:so_mark_from_kaguya"],
        tone="violet", icon="cloud", pills=["loop-exempt"],
    )

    c.add_path("M 208,128 H 262", "blue", width=1.8)
    c.add_path("M 208,292 H 228 Q 234,292 234,286 V 176 Q 234,170 240,170 H 262", "blue", width=1.6)
    c.add_path("M 586,84 H 1034", "emerald", width=2.2)
    c.add_edge_label(814, 84, "DIRECT FAST PATH · KERNEL WIRE-SPEED", "emerald")
    c.add_path("M 586,112 H 998 Q 1004,112 1004,118 V 192 Q 1004,198 1010,198 H 1034", "rose", width=1.55)
    c.add_edge_label(814, 112, "BLOCK / DROP", "rose")
    c.add_path("M 438,206 V 246", "blue", width=1.8)
    c.add_edge_label(438, 226, "SPLICE (PROXY / :53 / DNAT / MITM)", "blue")
    c.add_path("M 274,412 V 206", "amber", dashed=True, width=1.5)
    c.add_edge_label(274, 308, "LOOKUP", "amber")
    c.add_path("M 586,282 H 608 Q 614,282 614,276 V 236 Q 614,230 620,230 H 650", "violet", width=1.7)
    c.add_edge_label(618, 254, "TCP/UDP", "violet")
    c.add_path("M 586,336 H 608 Q 614,336 614,342 V 364 Q 614,370 620,370 H 650", "amber", width=1.7)
    c.add_edge_label(618, 354, "DNS :53", "amber")
    c.add_path("M 650,428 H 586", "amber", width=1.8)
    c.add_edge_label(618, 428, "SYNC MAP", "amber")
    c.add_path("M 976,268 H 1004 Q 1008,268 1008,274 V 302 Q 1008,308 1014,308 H 1034", "violet", width=1.8)
    c.add_path("M 586,518 H 650", "cyan", dashed=True, width=1.5)
    c.add_edge_label(618, 518, "RINGBUF", "cyan")
    c.add_path("M 813,454 V 474", "cyan", dashed=True, width=1.4)
    c.add_path("M 976,288 H 981 Q 985,288 985,294 V 512 Q 985,518 981,518 H 976", "cyan", dashed=True, width=1.4)

    c.add_legend(
        608,
        [
            ("line", "emerald", "Kernel direct fast path"),
            ("line", "blue", "eBPF ingress / kaguyans splice"),
            ("line", "violet", "Userspace proxy & opt-in L7 MITM"),
            ("line", "amber", "Authentic DNS & DomainRegistry sync"),
            ("dashed", "cyan", "Moon telemetry & ringbuf"),
        ],
    )
    return c.render()


def build_routing_pipeline(theme: str) -> str:
    c = SvgCanvas(
        "routing-pipeline",
        theme,
        1240,
        590,
        "Kaguya Two-Tier Routing Pipeline & Authentic DNS Feedback Loop",
        "Shows kernel-level policy binding, pre-routing dnat/must/bump rules, outbound matching via domain_routing_map, and userspace SNI/Host cross-verification, authentic DNS DomainRegistry WAL loop, and kaguya explain diagnostics.",
    )

    c.add_zone(16, 16, 1208, 250, "STAGE 1 · KERNEL FAST EVALUATION (TCX eBPF)", "blue", sublabel="evaluated per packet / flow in statement order")

    c.add_card(
        34, 52, 232, 196,
        "1. Policy Bind",
        [
            "bold:LAN traffic (lan_interface):",
            "mono:L2 MAC · bridge FDB · iface",
            "---",
            "bold:Host traffic (wan_interface):",
            "mono:cgroup v2 PID · pname",
            "---",
            "Bind routing.interface or default",
        ],
        tone="slate", tag="INGRESS", icon="laptop", pills=["routing.policy"],
    )
    c.add_card(
        298, 52, 254, 196,
        "2. Pre-Routing rules {}",
        [
            "bold:Destination Override (dnat):",
            "First match rewrites target IP/port",
            "Keeps Host / TLS SNI & DNS intact",
            "---",
            "bold:Flow Controls (accumulate):",
            "mono:must (skip :53) · bump · MITM",
        ],
        tone="blue", tag="PRE-ROUTE", icon="filter", pills=["dnat(ip[:port])", "must / bump"],
    )
    c.add_card(
        584, 52, 272, 196,
        "3. Outbound Match (Kernel)",
        [
            "Evaluates rewritten target in order:",
            "mono:use(rule_set) · cond -> use(set)",
            "mono:dip · sip · dport · mac · client",
            "mono:pname · dscp · domain(...)",
            "---",
            "domain(...) reads domain_routing_map",
            "Ends at policy fallback: <outbound>",
        ],
        tone="blue", tag="POLICY", icon="layers", pills=["first match wins"],
    )

    c.add_badge_node(896, 52, 310, 56, "Kernel Direct Forward", "direct (no userspace capture / MITM)", tone="emerald", icon="network")
    c.add_badge_node(896, 120, 310, 52, "Drop in eBPF", "block verdict · immediate packet drop", tone="rose", icon="ban")
    c.add_badge_node(896, 184, 310, 64, "Userspace Handoff (kaguyans)", "proxy · plaintext :53 · dnat · bump · MITM", tone="violet", icon="swap")

    c.add_zone(16, 304, 1208, 236, "STAGE 2 · USERSPACE VERIFICATION, AUTHENTIC DNS LOOP & DIAGNOSTICS", "violet", sublabel="zero Fake-IP · verified hostnames")

    c.add_card(
        34, 340, 332, 182,
        "kaguya explain (Dry-Run)",
        [
            "Evaluates active daemon policy without",
            "sending target traffic or mutating state",
            "---",
            "mono:kaguya explain route https://example.com --resolve",
            "mono:kaguya explain dns example.com",
            "Shows policy, dnat, DNS & MITM chain",
        ],
        tone="cyan", tag="DIAGNOSTICS", icon="terminal", pills=["zero packets sent"],
    )
    c.add_card(
        398, 340, 396, 182,
        "Authentic DNS & DomainRegistry",
        [
            "Plaintext :53: dns-cache → surge → dns-router",
            "Real upstream A / AAAA replies (zero Fake-IP)",
            "---",
            "Sliding retention: max(TTL, dns_retention_window)",
            "Persisted to WAL: domain-registry.{base,journal}",
            "Projects active rule bitmaps → domain_routing_map",
        ],
        tone="amber", tag="NO FAKE-IP", icon="dns", pills=["DoH / DoT / DoQ / DoH3", "WAL"],
    )
    c.add_card(
        826, 340, 380, 182,
        "Sniff, Cross-Verify & Group Select",
        [
            "Sniffs TLS SNI / HTTP Host / QUIC Initial",
            "Cross-checks sniff_verify_mode vs DomainRegistry",
            "Re-evaluates domain dnat & rules (shared CDN safe)",
            "---",
            "Hands to L7 MITM or Outbound Group policy:",
            "mono:min_moving_avg · failover · selector · fixed",
        ],
        tone="violet", tag="VERIFY & DIAL", icon="shield", pills=["reroute_mode", "sniff_verify_mode"],
    )

    c.add_path("M 266,150 H 298", "blue", width=1.8)
    c.add_path("M 552,150 H 584", "blue", width=1.8)
    c.add_path("M 856,104 H 874 Q 880,104 880,98 V 86 Q 880,80 886,80 H 896", "emerald", width=1.9)
    c.add_path("M 856,146 H 896", "rose", width=1.6)
    c.add_path("M 856,192 H 874 Q 880,192 880,198 V 210 Q 880,216 886,216 H 896", "violet", width=1.9)
    c.add_path("M 1050,248 V 340", "violet", width=1.9)
    c.add_edge_label(1050, 286, "TCP / UDP FLOWS", "violet")
    c.add_path("M 950,248 V 280 Q 950,286 944,286 H 750 Q 744,286 744,292 V 340", "amber", width=1.7)
    c.add_edge_label(854, 286, "PLAINTEXT :53 DNS", "amber")
    c.add_path("M 642,340 V 248", "amber", width=1.9)
    c.add_edge_label(642, 286, "SYNC domain_routing_map", "amber")
    c.add_path("M 794,432 H 826", "amber", dashed=True, width=1.5)
    c.add_path("M 200,340 V 248", "cyan", dashed=True, width=1.5)
    c.add_edge_label(200, 286, "SAME RULE ENGINE", "cyan")

    c.add_legend(
        572,
        [
            ("line", "blue", "In-kernel eBPF evaluation"),
            ("line", "emerald", "Kernel direct fast path"),
            ("line", "violet", "Userspace splice & SNI verification"),
            ("line", "amber", "Authentic DNS & DomainRegistry feedback"),
            ("dashed", "cyan", "Dry-run explain / evidence lookup"),
        ],
    )
    return c.render()


def build_mitm_plugin_chain(theme: str) -> str:
    c = SvgCanvas(
        "mitm-plugin-chain",
        theme,
        1240,
        594,
        "Kaguya Transparent HTTP/1.1, HTTP/2 & HTTP/3 MITM Plugin Pipeline",
        "Shows three-gate admission, on-demand single-host ECDSA leaf signing, unified H1/H2/H3 Exchange demux, ordered bidirectional Go and Surge plugin execution, shared membuffer.Budget, Moon L7 inspection, and independently verified upstream pools.",
    )

    c.add_zone(16, 16, 246, 526, "THREE-GATE ADMISSION", "blue")
    c.add_zone(288, 16, 248, 526, "TLS / QUIC & H1–H3 DEMUX", "violet")
    c.add_zone(580, 16, 404, 526, "PLUGIN PIPELINE & SHARED BUDGET", "violet")
    c.add_zone(1012, 16, 212, 526, "VERIFIED UPSTREAM", "emerald")

    c.add_card(
        30, 52, 218, 224,
        "Admission Gates",
        [
            "All three gates must match:",
            "---",
            "bold:1. Global CA Active",
            "mono:mitm.enabled + valid Root CA",
            "bold:2. Client Admitted",
            "mono:client_source_address / override",
            "bold:3. Target Host & Port",
            "mono:Plugin HTTPScope / observe inspect",
        ],
        tone="blue", tag="OPT-IN", icon="filter", pills=["explicit opt-in"],
    )
    c.add_card(
        30, 356, 218, 166,
        "Unmatched Bypass",
        [
            "Non-admitted hosts, ports,",
            "or LAN devices skip TLS",
            "termination completely",
            "---",
            "Stays on kernel direct or",
            "transparent L4 stream relay",
        ],
        tone="emerald", tag="BYPASS", icon="check", pills=["zero TLS touch"],
    )

    c.add_card(
        302, 52, 220, 184,
        "Single-Host Leaf CA",
        [
            "On-demand ECDSA leaf (≤24h)",
            "256-entry LRU in component/ca",
            "---",
            "Single SNI/IP only — never probes",
            "upstream to mirror multi-SANs",
            "No downstream 0-RTT / Tickets",
        ],
        tone="violet", tag="PKI", icon="key", pills=["strict scope"],
    )
    c.add_card(
        302, 276, 220, 246,
        "Exchange & Demux",
        [
            "HTTP/1.1 · HTTP/2 · HTTP/3",
            "mono:quic-go TryReadEOF (H3)",
            "---",
            "Preserves Content-Length: 0 &",
            "immediate streaming uploads",
            "---",
            "Coalesced H2/H3: up to 32",
            "per-authority chains/conn",
            "Cross-host H1 → 421 Reject",
        ],
        tone="blue", tag="H1–H3", icon="layers", pills=["per-authority"],
    )

    c.add_card(
        594, 52, 376, 244,
        "Ordered Plugin Middleware Chain",
        [
            "bold:Request:  top → bottom  (A → B → Upstream)",
            "bold:Response: bottom → top  (Upstream → B → A)",
            "---",
            "bold:Native Go SDK (component/plugin):",
            "mono:Snapshot · Replace · Transform · codec",
            "e.g. kaguya-mitm-youtube, kaguya-mitm-bilijump",
            "---",
            "bold:Surge .sgmodule Runtime:",
            "URL/Header rewrite · Map Local · JS scripts",
            "QuickJS VM or cgroup-bounded Node.js worker",
            "Per-LAN-device isolated $persistentStore",
        ],
        tone="violet", tag="L7 SDK", icon="code", pills=["declaration order", "PreserveRoute"],
    )
    c.add_card(
        594, 344, 182, 178,
        "membuffer.Budget",
        [
            "Shared cap across all",
            "buffered HTTP & gRPC",
            "bodies & codecs",
            "---",
            "Reserve before alloc",
            "Refcounted Close()",
            "mono:default 256 MiB",
        ],
        tone="amber", icon="db", pills=["OOM-safe"],
    )
    c.add_card(
        788, 344, 182, 178,
        "Moon L7 Inspect",
        [
            "Dynamic on-demand",
            "header & body tap",
            "mono:PreserveRoute: true",
            "---",
            "Redacts Auth / Cookie",
            "HAR · CSV · JSONL",
            "Zero-disk TLS keylog",
        ],
        tone="cyan", icon="eye", pills=["observe inspect"],
    )

    c.add_card(
        1026, 52, 184, 244,
        "Verified Upstream",
        [
            "Independent TLS / QUIC",
            "server cert validation",
            "Never trusts Flow.Host",
            "---",
            "Per-client isolated pools",
            "keyed by full dial plan",
            "---",
            "Safe retry via snapshot",
            "or 64 KiB prefix buffer",
        ],
        tone="emerald", icon="lock", pills=["TLS / H3 verified"],
    )
    c.add_card(
        1026, 344, 184, 134,
        "Synthetic Response",
        [
            "Map Local or plugin",
            "generated response",
            "short-circuits cleanly",
            "with zero upstream dial",
        ],
        tone="slate", icon="bolt", pills=["0 upstream RTT"],
    )

    c.add_path("M 139,276 V 356", "emerald", width=1.8)
    c.add_edge_label(139, 316, "NO MATCH", "emerald")
    c.add_path("M 248,144 H 302", "blue", width=1.9)
    c.add_edge_label(275, 126, "ADMIT", "blue")
    c.add_path("M 412,236 V 276", "violet", width=1.8)
    c.add_edge_label(412, 256, "ALPN H1/H2/H3", "violet")
    c.add_path("M 522,332 H 544 Q 550,332 550,326 V 138 Q 550,132 556,132 H 594", "violet", width=1.8)
    c.add_edge_label(550, 174, "REQ", "violet")
    c.add_path("M 594,232 H 574 Q 568,232 568,238 V 386 Q 568,392 562,392 H 522", "blue", width=1.7)
    c.add_edge_label(568, 308, "RESP", "blue")
    c.add_path("M 970,132 H 1026", "emerald", width=1.9)
    c.add_edge_label(998, 114, "FWD", "emerald")
    c.add_path("M 1026,196 H 970", "violet", width=1.7)
    c.add_edge_label(998, 214, "RESP", "violet")
    c.add_path("M 970,264 H 992 Q 998,264 998,270 V 405 Q 998,411 1004,411 H 1026", "default", dashed=True, width=1.5)
    c.add_edge_label(998, 336, "MOCK", "default")
    c.add_path("M 685,296 V 344", "amber", dashed=True, width=1.6, arrow_start=True)
    c.add_edge_label(685, 320, "RESERVE", "amber")
    c.add_path("M 879,296 V 344", "cyan", dashed=True, width=1.6)
    c.add_edge_label(879, 320, "TAP", "cyan")

    c.add_legend(
        574,
        [
            ("line", "blue", "Admission & downstream response"),
            ("line", "violet", "MITM TLS & request plugin chain"),
            ("line", "emerald", "Bypass & verified upstream"),
            ("dashed", "amber", "Shared body memory reservation"),
            ("dashed", "cyan", "Moon L7 inspection & keylog tap"),
        ],
    )
    return c.render()


def build_process_replacement(theme: str) -> str:
    c = SvgCanvas(
        "process-replacement",
        theme,
        1240,
        522,
        "Kaguya Zero-Downtime Same-PID Binary Process Replacement",
        "Shows four ordered handover phases across execve (candidate preflight with sealed memfd inputs, BPF guard pinning and FD preservation, same-PID execve replacement, and deterministic replay with atomic BPF link swap) plus the eBPF crash-safety guard.",
    )

    c.add_zone(16, 16, 1208, 326, "SAME-PID ZERO-DROP BINARY REPLACEMENT (kaguya reload)", "blue", sublabel="preserves PID · systemd supervision · active flows")

    c.add_card(
        32, 54, 272, 268,
        "01 · Candidate Preflight",
        [
            "Spawns target ELF as short-lived",
            "preflight child (KAGUYA_PREFLIGHT_FD)",
            "---",
            "Validates config.kaguya & check-kernel",
            "Runs Configured.Preflight &",
            "LoadResources on candidate binary",
            "---",
            "Seals all raw config / sub / module",
            "bytes into read-only memfd:",
            "mono:kaguya-prepared-inputs",
            "---",
            "accent:Failure → aborts cleanly, live",
            "accent:traffic untouched",
        ],
        tone="slate", tag="PREFLIGHT", icon="check", line_gap=15,
    )
    c.add_card(
        334, 54, 272, 268,
        "02 · Guard Pin & Freeze",
        [
            "Pins live BPF links (TCX, SK_LOOKUP,",
            "cgroup hooks) & netns descriptors:",
            "mono:/sys/fs/bpf/kaguya/guards/",
            "Writes replacement_pending marker",
            "---",
            "Clears FD_CLOEXEC selectively on:",
            "mono:/var/run/kaguya.lock · API sock",
            "mono:kaguyans FD · sealed memfd",
            "mono:KAGUYA_EXEC_FD handoff state",
            "---",
            "Active flows keep forwarding in",
            "kernel during control freeze",
        ],
        tone="amber", tag="PIN & FREEZE", icon="lock", line_gap=15,
    )
    c.add_card(
        636, 54, 272, 268,
        "03 · Same-PID execve",
        [
            "Replaces process image in place on",
            "the verified binary descriptor",
            "---",
            "bold:Preserved seamlessly:",
            "· Exact PID & cgroup placement",
            "· systemd NOTIFY_SOCKET state",
            "· Inherited lock & API sockets",
            "· Attached kernel eBPF programs",
            "---",
            "accent:Zero detach window — packets",
            "accent:neither leak direct nor drop",
        ],
        tone="blue", tag="EXECVE", icon="refresh", line_gap=15,
    )
    c.add_card(
        938, 54, 272, 268,
        "04 · Replay & Link Swap",
        [
            "Replays sealed memfd inputs",
            "deterministically (zero network I/O;",
            "ErrInputReplay aborts safely)",
            "---",
            "Compiles new eBPF bytecode &",
            "rebuilds userspace control plane",
            "---",
            "Atomically updates pinned BPF",
            "links to new programs, then unpins",
            "mono:/sys/fs/bpf/kaguya/guards/",
            "---",
            "accent:Moon capture & keylog preserved",
        ],
        tone="emerald", tag="ATOMIC SWAP", icon="bolt", line_gap=15,
    )

    c.add_path("M 304,188 H 334", "amber", width=2.0)
    c.add_path("M 606,188 H 636", "blue", width=2.2)
    c.add_path("M 908,188 H 938", "emerald", width=2.0)

    c.add_zone(16, 368, 1208, 102, "CRASH SAFETY GUARD (unexpected_exit_behavior)", "rose", dashed=True, sublabel="eBPF exit tracepoint · protects against SIGKILL")
    c.add_badge_node(
        32, 400, 560, 56,
        "Kernel Exit Tracepoint Monitor",
        "Watches daemon PID termination while BPF programs remain attached",
        tone="rose", icon="alert",
    )
    c.add_badge_node(
        636, 400, 264, 56,
        "bypass (Fail-Open)",
        "Switches managed traffic to direct",
        tone="emerald", icon="network",
    )
    c.add_badge_node(
        946, 400, 264, 56,
        "block (Fail-Closed)",
        "Drops managed outbound traffic",
        tone="rose", icon="ban",
    )

    c.add_path("M 592,428 H 636", "rose", width=1.6)
    c.add_path("M 900,428 H 946", "rose", dashed=True, width=1.4, arrow=False)
    c.add_edge_label(923, 428, "OR", "rose")
    c.add_path("M 470,322 V 400", "rose", dashed=True, width=1.4)
    c.add_edge_label(470, 355, "ON UNEXPECTED SIGKILL", "rose")

    c.add_legend(
        504,
        [
            ("box", "slate", "Preflight validation"),
            ("box", "amber", "Pinned BPF guards & FDs"),
            ("box", "blue", "In-place same-PID execve"),
            ("box", "emerald", "Atomic BPF link swap"),
            ("dashed", "rose", "SIGKILL fail-open / fail-closed guard"),
        ],
    )
    return c.render()


def build_moon_observability(theme: str) -> str:
    c = SvgCanvas(
        "moon-observability",
        theme,
        1240,
        580,
        "Moon & Pancake Real-Time Observability Architecture",
        "Shows four telemetry producers feeding bounded in-memory rings in Moon Hub, served over admin-only resumable SSE and REST APIs to Pancake Web UI, CLI/TUI, and zero-disk Wireshark TLS keylog streaming.",
    )

    c.add_zone(16, 16, 286, 514, "TELEMETRY PRODUCERS", "blue")
    c.add_zone(336, 16, 376, 514, "MOON HUB (IN-MEMORY RINGS)", "cyan", sublabel="zero disk")
    c.add_zone(746, 16, 478, 514, "ADMIN-ONLY API & CLIENTS", "violet", sublabel="/api/moon/*")

    # Left: 4 Producers
    c.add_badge_node(30, 56, 258, 86, "eBPF RingBuf", "Kernel direct flow open/close · bytes", tone="blue", icon="bolt")
    c.add_badge_node(30, 168, 258, 86, "Userspace TCP / UDP Relay", "Proxied flows · bytes · RTT · verdicts", tone="violet", icon="swap")
    c.add_badge_node(30, 280, 258, 86, "DNS Chain & DomainRegistry", "qname · answers · upstream · cache", tone="amber", icon="dns")
    c.add_badge_node(30, 392, 258, 86, "MITM L7 Inspector & Keylog", "H1/H2/H3 · TLS 1.2/1.3 secrets", tone="cyan", icon="shield")

    # Center: Moon Hub
    c.add_card(
        352, 56, 344, 152,
        "Active & Historical Flow Table",
        [
            "Tracks live userspace + kernel direct flows",
            "Fixed ring: observability.flow_history_size",
            "---",
            "GeoIP City / ASN auto-discovery (.mmdb)",
            "Correlates MAC / device directory & routes",
        ],
        tone="cyan", tag="FLOWS", icon="activity", pills=["flow_history_size: 4096"],
    )
    c.add_card(
        352, 224, 344, 146,
        "DNS & L7 Exchange Rings",
        [
            "Correlates DNS queries & opt-in MITM L7",
            "Request/response headers + bounded bodies",
            "---",
            "Sensitive headers redacted at capture time",
            "mono:Authorization · Cookie · X-Api-Key",
        ],
        tone="violet", tag="DNS + L7", icon="eye", pills=["default redaction"],
    )
    c.add_card(
        352, 386, 344, 126,
        "In-Memory TLS Keylog Ring",
        [
            "Indexed by flow_id, conn_id, client_random",
            "Legs: mitm_downstream · mitm_upstream · proxy",
            "Supports backfill + live tail without disk I/O",
        ],
        tone="amber", tag="ZERO-DISK", icon="key", pills=["ring_capacity: 4096"],
    )

    # Right: API Gate + 3 Consumers
    c.add_badge_node(
        762, 56, 446, 62,
        "Admin-Only REST & Resumable SSE (/api/moon/*)",
        "POST /api/moon/stream · REST queries · aggregations · exports",
        tone="violet", icon="lock",
    )
    c.add_card(
        762, 142, 446, 122,
        "Pancake Web Console (Cloudflare Kumo)",
        [
            "Live device-to-destination topology & traffic log",
            "2D / 3D global traffic map & multi-dim rankings",
            "Unified filter: tags (outbound:proxy) + rule predicates",
        ],
        tone="cyan", tag="WEB UI", icon="network", pills=["#observe/topology", "#observe/traffic"],
    )
    c.add_card(
        762, 282, 446, 114,
        "Interactive TUI & CLI (kaguya observe)",
        [
            "observe ui (--view flows|l7|dns|stats) · topology · stats",
            "Dynamic observe inspect · export HAR / CSV / JSONL",
        ],
        tone="blue", tag="CLI / TUI", icon="terminal", pills=["kaguya observe ui", "kaguya-client"],
    )
    c.add_card(
        762, 414, 446, 98,
        "Wireshark Live Decryption (observe keylog)",
        [
            "kaguya-client observe keylog pull --auto-enable",
            "Streams NSS SSLKEYLOGFILE straight into Wireshark",
        ],
        tone="amber", tag="PCAP", icon="key", pills=["--purge-on-exit", "0 router flash writes"],
    )

    # Edges (clean fan-in & fan-out, zero crossings)
    c.add_path("M 288,99 H 352", "blue", width=1.7)
    c.add_path("M 288,211 H 316 Q 322,211 322,205 V 158 Q 322,152 328,152 H 352", "violet", width=1.7)
    c.add_path("M 288,323 H 316 Q 322,323 322,317 V 296 Q 322,290 328,290 H 352", "amber", width=1.7)
    c.add_path("M 288,435 H 352", "cyan", width=1.7)

    # Moon Hub -> API Gate (clean vertical spine at x=728 in gap 712..746)
    c.add_path("M 696,132 H 722 Q 728,132 728,126 V 93 Q 728,87 734,87 H 762", "cyan", width=1.8)
    c.add_path("M 696,296 H 722 Q 728,296 728,290 V 126", "violet", width=1.6, arrow=False)
    c.add_path("M 696,448 H 722 Q 728,448 728,442 V 290", "amber", width=1.6, arrow=False)

    # API Gate -> 3 Consumers (clean left vertical spine inside right zone at x=754? Better: right edge x=1215 or top-down!)
    # Even cleaner: API Gate bottom -> Pancake, Pancake/CLI/Wireshark connected via right rail x=1216!
    c.add_path("M 985,118 V 142", "violet", width=1.8)
    c.add_path("M 1208,87 H 1214 Q 1218,87 1218,93 V 334 Q 1218,340 1214,340 H 1208", "blue", width=1.6)
    c.add_path("M 1218,334 V 457 Q 1218,463 1214,463 H 1208", "amber", width=1.6)

    c.add_legend(
        562,
        [
            ("line", "blue", "eBPF direct-flow ringbuf & CLI"),
            ("line", "violet", "Userspace L4/L7 & admin SSE/REST"),
            ("line", "cyan", "Moon Hub & Pancake Web UI"),
            ("line", "amber", "DNS correlation & zero-disk TLS keylog"),
        ],
    )
    return c.render()


def build_dns_domain_registry(theme: str) -> str:
    c = SvgCanvas(
        "dns-domain-registry",
        theme,
        1240,
        566,
        "Kaguya Transparent Port-53 DNS Chain & Authentic DomainRegistry",
        "Shows client port-53 queries entering the modular DNS plugin chain (dns-cache, surge, dns-router over DoH/DoT/DoQ/DoH3) or bypassing via must rules, returning authentic upstream A/AAAA answers while persisting real IP-domain mappings to WAL and syncing kernel domain_routing_map.",
    )

    c.add_zone(16, 16, 224, 496, "CLIENT & EXEMPTION", "slate", dashed=True)
    c.add_zone(266, 16, 560, 496, "PLAINTEXT PORT-53 DNS PLUGIN CHAIN", "amber", sublabel="recommended order · no Fake-IP")
    c.add_zone(852, 16, 372, 496, "PERSISTENCE, KERNEL & BOOTSTRAP", "blue")

    # Left: Client + Exemption
    c.add_card(
        30, 56, 196, 162,
        "LAN / Host DNS (:53)",
        [
            "Plaintext UDP/TCP",
            "queries on port 53",
            "---",
            "Always receives 100%",
            "real upstream A/AAAA",
            "records (no Fake-IP)",
        ],
        tone="slate", tag=":53", icon="laptop", pills=["authentic IP"],
    )
    c.add_card(
        30, 310, 196, 168,
        "rules {} must Bypass",
        [
            "Exempts local resolvers",
            "from port-53 capture:",
            "mono:pname(mosdns) -> must",
            "---",
            "Routing still selects",
            "direct / proxy / block",
        ],
        tone="emerald", icon="check", pills=["skip capture"],
    )

    # Center: 3-Stage DNS Plugin Chain
    c.add_card(
        282, 56, 162, 232,
        "1. dns-cache",
        [
            "Caches raw upstream",
            "answers keyed by:",
            "· egress path",
            "· resolver identity",
            "· query flags",
            "---",
            "Failover never serves",
            "stale-egress answers",
            "Hits still refresh",
            "DomainRegistry",
        ],
        tone="amber", icon="db", pills=["egress-aware"], line_gap=15,
    )
    c.add_card(
        466, 56, 152, 232,
        "2. surge (opt)",
        [
            "Runs Surge DNS",
            "scripts & [Host]",
            "rewrites before",
            "upstream dispatch",
            "---",
            "Native dnat rules",
            "still take",
            "precedence over",
            "Surge [Host]",
        ],
        tone="violet", icon="code", pills=[".sgmodule"], line_gap=15,
    )
    c.add_card(
        640, 56, 170, 232,
        "3. dns-router",
        [
            "Request rules:",
            "mono:qname · qtype · sip",
            "→ tag / asis / reject",
            "---",
            "Response rules:",
            "mono:ip · upstream",
            "→ accept / reroute",
            "---",
            "Dials via Kaguya",
            "routing (UDP/DoH/DoQ)",
        ],
        tone="amber", icon="dns", pills=["DoH/DoT/DoQ/H3"], line_gap=15,
    )

    # Bottom Center: Upstream Encrypted Resolvers
    c.add_card(
        282, 344, 528, 134,
        "Encrypted & Standard Upstreams (Routed Through Kaguya)",
        [
            "Upstream connections dial via Kaguya's own routing rules using the resolver's host/IP",
            "Overseas DoH / DoT / DoQ / DoH3 automatically traverses your matched proxy group",
            "mono:udp:// · tcp:// · tls:// (DoT) · https:// (DoH) · quic:// (DoQ) · h3:// (DoH3)",
        ],
        tone="violet", tag="UPSTREAMS", icon="cloud", pills=["UDP/TCP", "DoT :853", "DoH / DoH3", "DoQ :853"],
    )

    # Right: DomainRegistry + Kernel Map + Internal Resolver
    c.add_card(
        868, 56, 340, 174,
        "DomainRegistry & WAL",
        [
            "Records validated A / AAAA delivered to clients",
            "Memory cap: dns_registry_memory_limit (64 MiB)",
            "Retention floor: max(TTL, dns_retention_window)",
            "---",
            "WAL: /var/lib/kaguya/domain-registry.{base,journal}",
            "Warm client caches match immediately on restart",
        ],
        tone="amber", tag="WAL", icon="db", pills=["default 168h", "crash-safe"],
    )
    c.add_card(
        868, 250, 340, 108,
        "eBPF domain_routing_map",
        [
            "Active rule bitmaps projected into kernel map",
            "Enables wire-speed kernel domain(...) routing",
        ],
        tone="blue", tag="KERNEL MAP", icon="bolt", pills=["zero userspace sniff"],
    )
    c.add_card(
        868, 378, 340, 114,
        "Isolated Internal Resolver",
        [
            "global.dns_resolver (default /etc/resolv.conf)",
            "Used for subscription hosts, proxy node domains,",
            "and dns-router bootstrap — loop-free & isolated",
        ],
        tone="slate", tag="BOOTSTRAP", icon="lock", pills=["SO_MARK exempt"],
    )

    # Edges (zero crossings!)
    c.add_path("M 226,136 H 282", "amber", width=1.8)
    c.add_edge_label(254, 118, "CAP", "amber")
    c.add_path("M 128,218 V 310", "emerald", dashed=True, width=1.6)
    c.add_edge_label(128, 264, "MUST", "emerald")

    c.add_path("M 444,172 H 466", "amber", width=1.7)
    c.add_path("M 618,172 H 640", "amber", width=1.7)

    # dns-router -> Upstreams -> reply back to DomainRegistry
    c.add_path("M 725,288 V 344", "violet", width=1.8)
    c.add_edge_label(725, 316, "QUERY / REPLY", "violet")

    # Chain -> DomainRegistry
    c.add_path("M 810,142 H 868", "amber", width=1.9)
    c.add_edge_label(839, 124, "A/AAAA", "amber")

    # DomainRegistry -> eBPF domain_routing_map
    c.add_path("M 1038,230 V 250", "blue", width=1.8)

    # Isolated resolver -> Upstreams bootstrap (dashed)
    c.add_path("M 868,434 H 810", "default", dashed=True, width=1.5)
    c.add_edge_label(839, 416, "BOOT", "default")

    c.add_legend(
        548,
        [
            ("line", "amber", "Plaintext :53 chain & authentic A/AAAA"),
            ("line", "violet", "Upstream encrypted DNS (DoH/DoT/DoQ/DoH3)"),
            ("line", "blue", "Projected kernel domain_routing_map"),
            ("dashed", "emerald", "rules {} must bypass / internal bootstrap"),
        ],
    )
    return c.render()


def build_api_security(theme: str) -> str:
    c = SvgCanvas(
        "api-security",
        theme,
        1240,
        566,
        "Kaguya API Access Control, Principal Resolution & Browser Defenses",
        "Shows four non-escalating authentication paths resolving to admin or user principals, enforced browser origin/CSRF/CA-fingerprint/reverse-proxy defense gates, and strict role-scoped API endpoints.",
    )

    c.add_zone(16, 16, 372, 496, "1. PRINCIPAL RESOLUTION", "blue", sublabel="fail-closed")
    c.add_zone(420, 16, 404, 496, "2. BROWSER & PROXY DEFENSE GATES", "violet", sublabel="CSRF · Origin · CSP")
    c.add_zone(856, 16, 368, 496, "3. ROLE-SCOPED ENDPOINTS", "emerald")

    # Col 1: 4 Auth Paths
    c.add_badge_node(30, 56, 344, 88, "Unix Socket (/var/run/kaguya.sock)", "Linux SO_PEERCRED · admin · rejects proxy headers", tone="blue", icon="terminal")
    c.add_badge_node(30, 164, 344, 88, "HTTPS Authorization: Bearer <key>", "Constant-time admin_key / user_key · 401 fail-closed", tone="violet", icon="key")
    c.add_badge_node(30, 272, 344, 88, "Signed Cookie (__Host-kaguya-session)", "HMAC-SHA256 bound to Host + key · instant rotation", tone="cyan", icon="lock")
    c.add_badge_node(30, 380, 344, 88, "Direct LAN (allow_lan_anonymous)", "Kernel-verified LAN device → user · no Forwarded/*", tone="amber", icon="laptop")

    # Col 2: Defense Gates
    c.add_card(
        436, 56, 372, 134,
        "Origin Allowlist & Fetch Metadata",
        [
            "Browser Origin / Sec-Fetch-* must match",
            "same-origin or exact HTTPS api.web_origins",
            "---",
            "Sec-Fetch-Site: cross-site management",
            "requests are unconditionally rejected",
        ],
        tone="violet", tag="ORIGIN", icon="shield",
    )
    c.add_card(
        436, 208, 372, 136,
        "Custom Header & Fingerprint Gates",
        [
            "Mutating /api/* requires header:",
            "mono:X-Kaguya-API: 1  (blocks form CSRF)",
            "---",
            "MITM toggles require current CA SHA-256:",
            "mono:X-Kaguya-MITM: <ca-sha256>",
        ],
        tone="blue", tag="CSRF", icon="lock",
    )
    c.add_card(
        436, 362, 372, 134,
        "Reverse Proxy Privilege Reduction & CSP",
        [
            "X-Kaguya-Proxy: 1 or Forwarded/* strips",
            "implicit LAN identity & CA/MITM challenges",
            "---",
            "Strict CSP: script-src 'self', style-src 'self'",
            "Zero inline <style>, zero external CDNs",
        ],
        tone="rose", tag="PROXY / CSP", icon="alert",
    )

    # Col 3: Scoped Endpoints
    c.add_card(
        872, 56, 336, 200,
        "Administrator Role (admin)",
        [
            "· Moon telemetry & live SSE (/api/moon/*)",
            "· Dynamic L7 inspect & TLS keylog export",
            "· Config reload, suspend & same-PID replace",
            "· Plugin status, Surge store & global settings",
            "· Explicit-MAC management across all devices",
        ],
        tone="violet", tag="ADMIN", icon="shield", pills=["Unix / admin_key"],
    )
    c.add_card(
        872, 280, 336, 178,
        "User Role (user)",
        [
            "· Self-device routing group & client-set",
            "  self-service (join / leave)",
            "· Self-device CA download & MITM toggle",
            "· Route explain diagnostics & basic status",
            "---",
            "accent:Cannot read Moon logs or other MACs",
        ],
        tone="emerald", tag="USER", icon="users", pills=["user_key / direct LAN"],
    )

    # Edges (clean vertical collectors in gaps x=404 and x=840)
    c.add_path("M 374,100 H 404 V 276 H 436", "blue", width=1.7)
    c.add_path("M 374,208 H 404", "violet", width=1.6, arrow=False)
    c.add_path("M 374,316 H 404", "cyan", width=1.6, arrow=False)
    c.add_path("M 374,424 H 404 V 276", "amber", width=1.6, arrow=False)
    c.add_path("M 404,122 H 436", "violet", width=1.6)
    c.add_path("M 404,424 H 436", "rose", width=1.6)

    c.add_path("M 808,122 H 840 V 156 H 872", "violet", width=1.8)
    c.add_path("M 808,276 H 840 V 156", "blue", width=1.6, arrow=False)
    c.add_path("M 808,424 H 840 V 368 H 872", "emerald", width=1.8)

    c.add_legend(
        548,
        [
            ("line", "blue", "Admin socket & CSRF gates"),
            ("line", "violet", "HTTPS Bearer auth & admin endpoints"),
            ("line", "emerald", "User-scoped self-service endpoints"),
            ("line", "rose", "Reverse-proxy privilege reduction & CSP"),
        ],
    )
    return c.render()


def build_outbound_connectivity(theme: str) -> str:
    c = SvgCanvas(
        "outbound-connectivity",
        theme,
        1240,
        540,
        "Kaguya Outbound Health State Machine & Kernel Fallback Leases",
        "Shows independent per-mode (tcp4, tcp6, udp4, udp6) health probing and hysteresis policies publishing into eBPF outbound_connectivity map with generation-scoped direct fallback leases.",
    )

    c.add_zone(16, 16, 708, 470, "PER-MODE HEALTH & HYSTERESIS (tcp4 · tcp6 · udp4 · udp6)", "blue", sublabel="per outbound group")
    c.add_zone(756, 16, 468, 470, "KERNEL CONNECTIVITY & FALLBACK", "emerald", sublabel="outbound_connectivity")

    # Left: State machine cards
    c.add_card(
        34, 56, 186, 140,
        "Probing",
        [
            "Startup or reload",
            "initial health check",
            "across group nodes",
        ],
        tone="slate", tag="INIT", icon="refresh", pills=["probe_timeout"],
    )
    c.add_card(
        266, 56, 188, 140,
        "Healthy",
        [
            "Probes every check_interval",
            "Observes live sessions",
            "Records moving RTT",
        ],
        tone="emerald", tag="ALIVE", icon="check", pills=["active node"],
    )
    c.add_card(
        520, 56, 188, 140,
        "Unavailable",
        [
            "All candidates failed",
            "Exponential backoff:",
            "mono:1s .. check_interval_max",
        ],
        tone="rose", tag="DOWN", icon="alert", pills=["auto-recover"],
    )

    c.add_card(
        34, 232, 326, 236,
        "Selection Hysteresis & Failover",
        [
            "bold:Latency policies:",
            "mono:min_moving_avg · min · min_avg10",
            "Switches node only when challenger",
            "beats active RTT by > check_tolerance",
            "---",
            "bold:Priority failover:",
            "Promotes higher-priority node only",
            "after continuous failure_recovery",
            "---",
            "mono:selector · fixed(n) · random",
        ],
        tone="blue", tag="POLICY", icon="filter", pills=["anti-flap"],
    )
    c.add_card(
        382, 232, 326, 236,
        "Session-Level Failure Isolation",
        [
            "Shared transport pools in",
            "mono:pkg/outbound/netproxy",
            "(HTTP/2 · QUIC · smux / yamux)",
            "---",
            "Distinguishes single-stream app",
            "errors from real transport loss",
            "---",
            "Triggers capability rediscovery on",
            "path failure without tearing down",
            "healthy sibling streams",
        ],
        tone="violet", tag="MUX SAFE", icon="shield", pills=["H2 / QUIC / mux"],
    )

    # Right: Kernel Connectivity & Fallback Leases
    c.add_card(
        772, 56, 436, 180,
        "eBPF outbound_connectivity Map",
        [
            "Group mode state published straight into kernel map",
            "---",
            "When group is Unavailable + no_connectivity_behavior: direct:",
            "· eBPF stamps a generation-scoped fallback token",
            "  on direct fallback flows (TCP state & UDP cache)",
            "· Normal direct flows stay owner=0 (never touched)",
        ],
        tone="amber", tag="BPF MAP", icon="db", pills=["generation token"],
    )
    c.add_card(
        772, 266, 436, 202,
        "Clean Recovery & Selective Retirement",
        [
            "When group returns to Healthy:",
            "---",
            "bold:route_change_behavior: close",
            "Incrementing fallback generation in eBPF retires",
            "ONLY temporary fallback flows from the old outage",
            "---",
            "accent:Ordinary direct connections & unrelated",
            "accent:groups continue completely undisturbed",
        ],
        tone="emerald", tag="RECOVERY", icon="bolt", pills=["zero collateral drop"],
    )

    # Edges (clean, zero crossings)
    c.add_path("M 220,126 H 266", "emerald", width=1.8)
    c.add_edge_label(243, 108, "OK", "emerald")
    c.add_path("M 454,104 H 520", "rose", width=1.8)
    c.add_edge_label(487, 88, "FAIL", "rose")
    c.add_path("M 520,154 H 454", "emerald", width=1.8)
    c.add_edge_label(487, 172, "RETRY OK", "emerald")

    # Probing -> Unavailable via bottom rail y=214
    c.add_path("M 127,196 V 208 Q 127,214 133,214 H 608 Q 614,214 614,208 V 196", "rose", dashed=True, width=1.5)
    c.add_edge_label(380, 214, "ALL CANDIDATES FAIL", "rose")

    # Publish to Kernel Map
    c.add_path("M 708,126 H 772", "amber", width=2.0)
    c.add_edge_label(740, 108, "PUBLISH", "amber")

    # Kernel Map -> Recovery
    c.add_path("M 990,236 V 266", "emerald", width=1.9)
    c.add_edge_label(990, 251, "GEN++ ON RECOVERY", "emerald")

    c.add_legend(
        522,
        [
            ("line", "emerald", "Healthy transition & clean recovery"),
            ("line", "rose", "Probe / path failure"),
            ("line", "amber", "Publish group state to eBPF map"),
            ("box", "blue", "Hysteresis & failover policy"),
            ("box", "violet", "Multiplex session isolation"),
        ],
    )
    return c.render()


def build_package_boundaries(theme: str) -> str:
    c = SvgCanvas(
        "package-boundaries",
        theme,
        1240,
        594,
        "Kaguya Package Architecture & Enforced Dependency Boundaries",
        "Shows enforced one-way package layering verified by make check-boundaries and make client-test, keeping standalone CGO_ENABLED=0 clients, apiserver, control plane, and plugin SDK cleanly decoupled.",
    )

    c.add_zone(16, 16, 1208, 430, "ENFORCED ONE-WAY LAYERING (make check-boundaries · make client-test)", "blue")
    c.add_zone(16, 466, 1208, 84, "FORBIDDEN DEPENDENCIES (CI-ENFORCED ISOLATION)", "rose", dashed=True)

    # Row 1: Entrypoints
    c.add_card(
        34, 52, 412, 92,
        "Standalone Client (CGO_ENABLED=0)",
        [
            "mono:cmd/kaguya-client · client/cli · client/tui",
            "Zero daemon, eBPF, or CGO dependencies",
        ],
        tone="cyan", tag="CLIENT", icon="terminal",
    )
    c.add_card(
        476, 52, 728, 92,
        "Daemon Entry & Wiring",
        [
            "mono:cmd/ (kaguya CLI) · internal/daemon · internal/compiledplugins",
            "Wires control plane, apiserver, webui, handoff, and compiled plugins",
        ],
        tone="blue", tag="DAEMON", icon="server",
    )

    # Row 2: API / Web / Control / Plugins
    c.add_card(
        34, 186, 286, 108,
        "API Contract & Client",
        [
            "mono:api/ · api/client",
            "Daemon-free REST / SSE types",
            "& typed HTTP/Unix client",
        ],
        tone="cyan", tag="API", icon="layers",
    )
    c.add_card(
        346, 186, 268, 108,
        "API Server & Web UI",
        [
            "mono:internal/apiserver · webui",
            "Typed api interfaces + embedded",
            "React / Kumo frontend (web/)",
        ],
        tone="violet", tag="WEB", icon="network",
    )
    c.add_card(
        640, 186, 276, 108,
        "Control Plane & eBPF",
        [
            "mono:control/ · control/kern/ · trace/",
            "TCX eBPF, kaguyans, DNS relay,",
            "DomainRegistry & Moon collector",
        ],
        tone="blue", tag="EBPF", icon="bolt",
    )
    c.add_card(
        942, 186, 262, 108,
        "Compiled Plugins",
        [
            "mono:plugins/{surge,dns-router,dns-cache}",
            "Out-of-tree via plugins.cfg / go.work",
            "(youtube, bilijump, custom Go)",
        ],
        tone="amber", tag="PLUGINS", icon="code",
    )

    # Row 3: Domain Subsystems + Leaf Contract
    c.add_card(
        34, 336, 558, 94,
        "Domain Subsystems (component/*)",
        [
            "mono:component/{mitm, outbound, routing, pluginhost, ca, clientset, sniffing}",
            "Reusable protocol, certificate, routing & MITM engines",
        ],
        tone="violet", tag="SUBSYSTEMS", icon="package",
    )
    c.add_card(
        618, 336, 586, 94,
        "Leaf Plugin SDK & Standalone Libraries",
        [
            "mono:component/plugin (leaf SDK) · pkg/{outbound, membuffer, config_parser, dnswire, geodata, trie}",
            "Decoupled leaf contract imported by plugins & subsystems",
        ],
        tone="emerald", tag="LEAF PKG", icon="db",
    )

    # Forbidden rules row
    c.add_badge_node(34, 496, 372, 42, "control ↛ daemon / apiserver / plugins", "Core datapath stays independent of HTTP & concrete plugins", tone="rose", icon="ban")
    c.add_badge_node(434, 496, 372, 42, "apiserver ↛ control / plugins / daemon", "HTTP server depends only on typed api interfaces", tone="rose", icon="ban")
    c.add_badge_node(834, 496, 370, 42, "client & api ↛ control / config / component", "Standalone client builds cleanly with CGO_ENABLED=0", tone="rose", icon="ban")

    # Edges (clean downward hierarchy, zero crossings!)
    # Client -> API Contract
    c.add_path("M 177,144 V 186", "cyan", width=1.8)
    # Daemon -> API Server, Control Plane, Plugins
    c.add_path("M 560,144 V 162 Q 560,166 554,166 H 486 Q 480,166 480,170 V 186", "violet", width=1.7)
    c.add_path("M 778,144 V 186", "blue", width=1.9)
    c.add_path("M 1073,144 V 186", "amber", width=1.8)

    # API Server -> API Contract (horizontal left)
    c.add_path("M 346,240 H 320", "cyan", width=1.6)

    # Control Plane -> Domain Subsystems & Leaf
    c.add_path("M 716,294 V 310 Q 716,315 710,315 H 446 Q 440,315 440,320 V 336", "violet", width=1.7)
    c.add_path("M 778,294 V 336", "emerald", width=1.7)

    # Plugins -> Leaf Plugin SDK
    c.add_path("M 1073,294 V 336", "emerald", width=1.8)

    # Domain Subsystems -> Leaf Libraries (horizontal right)
    c.add_path("M 592,383 H 618", "emerald", width=1.7)

    c.add_legend(
        576,
        [
            ("box", "cyan", "Standalone client & API contract"),
            ("box", "blue", "Daemon & eBPF control plane"),
            ("box", "violet", "Web/API server & domain subsystems"),
            ("box", "amber", "First-party & out-of-tree plugins"),
            ("box", "emerald", "Leaf SDK & pkg/* libraries"),
        ],
    )
    return c.render()


def main() -> None:
    OUT_DIR.mkdir(parents=True, exist_ok=True)
    builders = {
        "data-plane": build_data_plane,
        "routing-pipeline": build_routing_pipeline,
        "mitm-plugin-chain": build_mitm_plugin_chain,
        "process-replacement": build_process_replacement,
        "moon-observability": build_moon_observability,
        "dns-domain-registry": build_dns_domain_registry,
        "api-security": build_api_security,
        "outbound-connectivity": build_outbound_connectivity,
        "package-boundaries": build_package_boundaries,
    }
    for name, fn in builders.items():
        for theme in ("light", "dark"):
            suffix = "-dark" if theme == "dark" else ""
            out = OUT_DIR / f"{name}{suffix}.svg"
            out.write_text(fn(theme), encoding="utf-8")
            print(f"Wrote {out.relative_to(REPO_ROOT)}")


if __name__ == "__main__":
    main()
