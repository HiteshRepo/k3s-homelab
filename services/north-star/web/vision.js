// Vision tab: the vision board, read from the vault's north-star-vision/vision.md (your own words,
// editable in Obsidian) plus an optional photo. All text is set with textContent, never as HTML.
//
// vision.md format:
//   # Title                      → the big line
//   text before the first ##     → the lead
//   ## Label                     → a section; the first one sits beside the photo
//   **Headline**                 → the section's headline
//   plain lines                  → the section's body
//   → Target                     → the section's target, shown last
//   - Tag · text                 → an item (the "Today" chips)
//   > Quote                      → the closing line
(function (root) {
  "use strict";

  function newSection(label) { return { label, headline: "", body: [], target: "", items: [] }; }

  /** Parse vision.md into {title, lead, quote, sections[]}. Pure, for node tests. */
  function parse(md) {
    const out = { title: "", lead: "", quote: "", sections: [] };
    const lead = [];
    let cur = null;
    String(md || "").split(/\r?\n/).forEach((raw) => {
      const line = raw.trim();
      if (!line) return;
      let m;
      if ((m = line.match(/^#\s+(.*)$/))) { out.title = m[1].trim(); return; }
      if ((m = line.match(/^##\s+(.*)$/))) { cur = newSection(m[1].trim()); out.sections.push(cur); return; }
      if ((m = line.match(/^>\s*(.*)$/))) { out.quote = m[1].trim(); return; }
      if (!cur) { lead.push(line); return; }
      if ((m = line.match(/^\*\*(.+)\*\*$/))) { cur.headline = m[1].trim(); return; }
      if ((m = line.match(/^→\s*(.*)$/))) { cur.target = m[1].trim(); return; }
      if ((m = line.match(/^[-*]\s+(.*)$/))) {
        const at = m[1].indexOf(" · ");
        cur.items.push(at < 0 ? { tag: "", text: m[1] } : { tag: m[1].slice(0, at).trim(), text: m[1].slice(at + 3).trim() });
        return;
      }
      cur.body.push(line);
    });
    out.lead = lead.join(" ");
    return out;
  }

  function create(deps) {
    const { el, api } = deps;
    let cache = null, photoUrl = "", error = "";

    function sectionCard(s, cls) {
      return el("section", "card vision-card " + (cls || ""),
        el("div", "lbl vision-label", s.label),
        s.headline ? el("h3", null, s.headline) : null,
        s.body.map((b) => el("p", "vision-body", b)),
        s.items.length ? el("ul", "vision-items", s.items.map((it) =>
          el("li", null, it.tag ? el("strong", null, it.tag + " · ") : null, it.text))) : null,
        s.target ? el("p", "vision-target", s.target) : null);
    }

    function photo() {
      if (photoUrl) {
        const img = el("img", "vision-photo");
        img.src = photoUrl;
        img.alt = "Family photo";
        return img;
      }
      return el("div", "vision-photo empty-photo", "Add photo.jpg to the vault's north-star-vision folder");
    }

    function build() {
      if (error) return [el("p", "empty", error)];
      if (!cache) return [el("p", "muted", "Loading your vision…")];
      const v = parse(cache.markdown);
      const [first, ...rest] = v.sections;
      const today = rest.filter((s) => s.items.length);
      const cards = rest.filter((s) => !s.items.length);
      return [
        el("section", "vision-head", el("div", "eyebrow", "Vision · read it slowly"), v.title ? el("h2", "vision-title", v.title) : null, v.lead ? el("p", "vision-lead", v.lead) : null),
        first ? el("div", "vision-hero", sectionCard(first, "hero"), photo()) : null,
        cards.length ? el("div", "vision-grid", cards.map((s) => sectionCard(s))) : null,
        ...today.map((s) => sectionCard(s, "today")),
        v.quote ? el("p", "vision-quote", v.quote) : null,
      ].filter(Boolean);
    }

    async function refresh(onChange) {
      try {
        const res = await api("api/vision", { cache: "no-store" });
        if (!res) return;
        const body = await res.json();
        if (!res.ok || !body.success) { error = body.error || "Couldn't load your vision."; cache = null; onChange(); return; }
        error = "";
        cache = body.data;
        if (cache.photo) {
          const pr = await api("api/vision/photo", { cache: "no-store" });
          if (pr && pr.ok) {
            const url = URL.createObjectURL(await pr.blob());
            if (photoUrl) URL.revokeObjectURL(photoUrl);
            photoUrl = url;
          }
        } else if (photoUrl) { URL.revokeObjectURL(photoUrl); photoUrl = ""; }
        onChange();
      } catch (_) {
        error = "Couldn't load your vision. Check that the north-star service can read the vault.";
        onChange();
      }
    }

    return { build, refresh };
  }

  const exported = { parse, create };
  if (typeof module !== "undefined" && module.exports) module.exports = exported;
  else root.NorthStarVision = exported;
})(typeof window !== "undefined" ? window : globalThis);
