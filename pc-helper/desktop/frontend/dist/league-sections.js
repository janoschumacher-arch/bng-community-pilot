// Only the public sections from the selected profile. Pictures are rendered
// locally from immutable workshop choices, independently of today's avatar.
(() => {
  "use strict";
  const t = globalThis.BngLocale?.text || (value => value);
  const labels = {gallery:t("Galerie"), favorite:t("Lieblingsduelle"), report:t("Spielberichte")};
  const limits = {gallery:80, favorite:120, report:750};

  function validPost(kind, entry) {
    return Number.isSafeInteger(entry?.at) && entry.at > 0 && entry.at <= 8640000000000000 &&
      typeof entry.caption === "string" && entry.caption.trim() === entry.caption &&
      (kind !== "report" || entry.caption !== "") && [...entry.caption].length <= limits[kind] &&
      !/[\x00-\x08\x0b-\x1f\x7f-\x9f\u202a-\u202e\u2066-\u2069\ud800-\udfff]/u.test(entry.caption);
  }

  function render({panel,p,node,timestamp,gameLink,postLink,about,guest}) {
    // Earlier clients and test bridges supplied only these two public blocks.
    if (!Array.isArray(p.sections)) {
      about();
      guest();
      return;
    }
    // A post reference belongs to exactly one displayed contribution. It
    // cannot also identify a history row, even if the game is the same.
    const refs = new Set(p.history.entries.map(entry=>entry?.ref)), ambiguous = new Set();
    for (const {kind,entries} of p.sections) {
      if (!["favorite","report"].includes(kind) || !Array.isArray(entries)) continue;
      for (const post of entries) {
        if (typeof post?.postRef !== "string") continue;
        if (refs.has(post.postRef)) ambiguous.add(post.postRef);
        refs.add(post.postRef);
      }
    }
    const seen = new Set();
    for (const {kind,entries} of p.sections) {
      if (seen.has(kind)) continue;
      seen.add(kind);
      if (kind === "about") { about(); continue; }
      if (kind === "guest") { guest(); continue; }
      if (!Object.hasOwn(labels,kind) || !Array.isArray(entries) ||
          entries.length > (kind === "report" ? 100 : 8)) continue;

      const gallery = kind === "gallery";
      const group = node("div",gallery ? "league-album" : "league-stories");
      for (const post of entries) {
        if (!validPost(kind,post)) continue;
        if (gallery) {
          const art = globalThis.W2Avatar;
          if (!art?.valid(post.avatar) || post.historyIndex !== undefined || post.postRef !== undefined) continue;
          const img = node("img");
          img.alt = t("Gespeichertes Outfit");
          img.width = img.height = 144;
          img.src = "data:image/svg+xml;base64," + btoa(art.render(post.avatar));
          group.append(node("figure","",img,node("figcaption","",post.caption || timestamp(post.at,"meta"))));
          continue;
        }
        if (post.avatar !== undefined) continue;
        const index = post.historyIndex;
        const game = post.postRef === undefined && Number.isSafeInteger(index) && index >= 0 ? p.history.entries[index] : null;
        const head = node("div","league-post-head");
        if (game) {
          head.append(node("strong","",p.name + " " + game.score + " " + game.name),
            node("span","meta",p.mode === "roper" ? "Roper" : "BnG"," · ",timestamp(game.at)));
          gameLink(head,game,index,kind);
        } else {
          // Only the detail response knows the game's mode and score here.
          // Earlier bridges expose the publication time without a link.
          const linked = index === undefined && typeof post.postRef === "string" &&
            /^[0-9a-f]{64}$/.test(post.postRef) && !ambiguous.has(post.postRef);
          if (!linked) head.append(node("strong","",t("Partie außerhalb dieser Verlaufsseite")));
          head.append(node("span","meta",t("Veröffentlicht am")," ",timestamp(post.at)));
          if (linked) postLink(head,post,group.childElementCount,kind);
        }
        const article = node("article","",head);
        if (post.caption) article.append(node("p","",post.caption));
        group.append(article);
      }
      if (!group.childElementCount) continue;
      const count = node("span","",group.childElementCount);
      count.setAttribute("aria-hidden","true");
      const summary = node("summary","",labels[kind],count);
      const details = node("details","league-posts",summary,group);
      details.dataset.leagueSection = kind;
      panel.append(details);
    }
  }
  window.BngLeagueSections = Object.freeze({render});
})();
