// Local preview only. The caller owns the private session, navigation and RPC.
(() => {
  "use strict";
  const t = globalThis.BngLocale?.text || (s => s);
  const banners = {coast:t("Käseküste"),dusk:t("Abendrot"),polar:t("Nordlicht")};
  const accents = {honey:t("Honiggelb"),mint:t("Minzgrün"),rose:t("Koralle"),blue:t("Eisblau")};
  const areas = {about:t("Über mich"),gallery:t("Galerie"),favorite:t("Lieblingsduelle"),report:t("Spielberichte"),guest:t("Gästebuch")};
  const validText = (text,max) => typeof text === "string" && text.length <= max * 2 && [...text].length <= max &&
    !/[\x00-\x08\x0b-\x1f\x7f-\x9f\u202a-\u202e\u2066-\u2069\ud800-\udfff]/u.test(text);
  const pinRef = ref => typeof ref === "string" && /^[a-f0-9]{64}$/.test(ref);
  const valid = d => d && Object.hasOwn(banners,d.banner) && Object.hasOwn(accents,d.accent) &&
    (d.pins == null || (Array.isArray(d.pins) && d.pins.length <= 3 &&
      d.pins.every(pinRef) && new Set(d.pins).size === d.pins.length)) &&
    validText(d.motto,64) && validText(d.bio,350) && Array.isArray(d.order) &&
    d.order.every(k => typeof k === "string" && Object.hasOwn(areas,k)) && new Set(d.order).size === d.order.length;
  const sameList = (a,b) => a.length === b.length && a.every((key,index) => key === b[index]);
  const same = (a,b) => a.motto === b.motto && a.bio === b.bio && a.accent === b.accent && a.banner === b.banner &&
    sameList(a.order,b.order) && (a.pins == null ? b.pins == null : b.pins != null && sameList(a.pins,b.pins));

  // Older replies include only the titles. Do not turn an absent selection
  // into an explicit instruction to clear the player's existing pins.
  function validPins({mode,choices,pins,design}) {
    if (!Array.isArray(pins) || pins.length > 3 || !pins.every(s => validText(s,240) && s.trim())) return false;
    if (choices === undefined) return design.pins == null;
    if (!Array.isArray(choices) || choices.length > 4096 || !Array.isArray(design.pins) ||
        pins.length !== design.pins.length) return false;
    const refs = new Set();
    for (const item of choices) {
      if (!pinRef(item?.ref) || refs.has(item.ref) || !["bng","roper","both"].includes(item.mode) ||
          !["badge","record","cup","honor"].includes(item.family) || typeof item.kind !== "string" || !item.kind ||
          !validText(item.title,240) || !item.title.trim() || !validText(item.detail,300) || !item.detail.trim() ||
          !Number.isSafeInteger(item.at) || item.at < 1 || item.at > 8640000000000000) return false;
      const index = design.pins.indexOf(item.ref);
      if (index < 0 ? item.slot !== undefined || (item.mode !== mode && item.mode !== "both") :
          item.slot !== index + 1 || pins[index] !== item.title) return false;
      if (item.level !== undefined && !["Bronze","Silber","Gold","Diamant","Legendär"].includes(item.level)) return false;
      refs.add(item.ref);
    }
    return design.pins.every(ref => refs.has(ref));
  }

  function build({data, mount, button, node, block, actions, portrait, note, label, live, commit}) {
    const original = data.design;
    const d = {...original,order:[...original.order]};
    if (original.pins) d.pins = [...original.pins];
    const heading = node("h3","subhead",t("Profil bearbeiten"));
    const intro = block("league-title",node("p","",t("Liga-Profil") + " · BnG + Roper"),heading);
    const title = block("league-banner",portrait(data.name),intro,node("strong","tag",data.name));
    const columns = block("league-design-columns");
    const style = block("league-design-card"), layout = block("league-design-card");
    columns.append(style,layout);
    const renderTitle = () => {
      title.className = "league-banner league-" + d.banner + " league-" + d.accent;
    };
    renderTitle();

    function options(key,description,choices) {
      const bar = block("league-design-palette");
      const group = node("fieldset","",node("legend","field__label",description),bar);
      function mark() {
        for (const b of bar.children) b.setAttribute("aria-pressed",String(d[key] === b.dataset.option));
      }
      for (const [value,text] of Object.entries(choices)) {
        const b = button(text,() => {
          if (!live() || !mount.contains(b)) return;
          d[key] = value;
          mark();
          renderTitle();
        });
        b.dataset.option = value;
        b.classList.add("league-" + value,"design-" + key);
        bar.append(b);
      }
      mark();
      return group;
    }
    const inspect = button(t("Vorschau"),preview,"");
    inspect.dataset.designPreview = "";
    const invalid = note(t("Prüfe Text und Zeichenlänge."));
    const check = () => {
      const ok = valid(d);
      inspect.disabled = !ok;
      invalid.hidden = ok;
    };
    function field(key,text,limit,rows) {
      const control = node("textarea");
      control.rows = rows;
      control.autocomplete = "off";
      control.spellcheck = false;
      control.value = d[key];
      control.dataset.designText = key;
      control.setAttribute("aria-label",text);
      const frame = label(text,control);
      const counter = node("span","meta");
      frame.firstChild.append(counter);
      const update = () => {
        const value = control.value;
        d[key] = value;
        counter.textContent = (value.length > 2 * limit ? limit + "+" : [...value].length) + " / " + limit;
        control.setAttribute("aria-invalid",String(!validText(value,limit)));
        check();
      };
      control.addEventListener("input",update);
      update();
      return frame;
    }
    style.append(options("banner",t("Banner"),banners),options("accent",t("Akzentfarbe"),accents),
      field("motto",t("Motto"),64,1),field("bio",t("Über mich"),350,3));
    const rows = block("league-design-rows");
    function sections(focus) {
      rows.replaceChildren();
      for (const key of [...d.order,...Object.keys(areas).filter(k => !d.order.includes(k))]) {
        const index = d.order.indexOf(key);
        const show = node("input");
        show.type = "checkbox";
        show.checked = index >= 0;
        show.dataset.designVisible = key;
        show.setAttribute("aria-label",t("%s anzeigen",areas[key]));
        show.addEventListener("change",() => {
          if (!live() || !mount.contains(show)) return;
          if (show.checked) d.order.push(key);
          else d.order = d.order.filter(k => k !== key);
          sections(key);
        });
        const row = block("league-design-row",node("label","",show,node("span","",areas[key])));
        if (index >= 0) {
          const move = step => {
            const b = button(step === 1 ? "↓" : "↑",() => {
              if (!live() || !mount.contains(b)) return;
              d.order.splice(index,1);
              d.order.splice(index + step,0,key);
              sections(key);
            });
            b.disabled = index+step < 0 || index+step >= d.order.length;
            b.title = t(step === 1 ? "%s nach unten" : "%s nach oben",areas[key]);
            b.setAttribute("aria-label",b.title);
            return b;
          };
          row.append(node("b","",String(index+1)),move(-1),move(1));
        }
        rows.append(row);
      }
      if (focus) rows.querySelector('[data-design-visible="' + focus + '"]').focus();
      check();
    }
    sections();
    layout.append(node("h4","subhead",t("Öffentliche Bereiche")),rows,
      node("p","meta",t("Ausgeblendete Bereiche behalten ihre Inhalte. Beim Einblenden werden sie öffentlich.")));
    const choices = new Map((data.choices || []).map(item => [item.ref,item]));
    const modes = {bng:"BnG",roper:"Roper",both:"BnG + Roper"};
    const date = new Intl.DateTimeFormat(globalThis.BngLocale?.locale || "de-DE",{dateStyle:"medium"});
    const awardName = item => (window.BngLeagueShelf?.title(item) || item.title) +
      (item.level ? " · " + t(item.level) : "");
    const awardInfo = item => window.BngLeagueShelf?.detail(item) || item.detail;
    const caption = item => [awardName(item),modes[item.mode],date.format(item.at)].join(" · ");
    const pinHeading = n => block("design-pin-head",node("h4","subhead",t("Angeheftete Erfolge")),
      node("span","design-pin-count",n + " / 3"));
    const pins = block("league-design-card");
    function pinList(selection,editable) {
      if (!selection.length) return note(t("Keine Erfolge angeheftet."));
      const list = node("ol","design-pin-list");
      for (const [index,key] of selection.entries()) {
        const item = choices.get(key);
        const row = node("li","design-pin-item",node("span","design-pin-position",String(index+1)),
          block("design-pin-copy",node("strong","",awardName(item)),
            node("span","meta",modes[item.mode] + " · " + date.format(item.at) + " · " + awardInfo(item))));
        if (editable) {
          const name = (index+1) + " · " + caption(item);
          const move = step => {
            const to = index + step;
            const b = button(step < 0 ? "↑" : "↓",() => {
              if (!live() || !mount.contains(b) || b.disabled) return;
              d.pins.splice(index,1);
              d.pins.splice(to,0,key);
              renderPins(to,step);
            });
            b.dataset.pinMove = String(step);
            b.disabled = to < 0 || to >= selection.length;
            b.title = t(step < 0 ? "%s nach oben" : "%s nach unten",name);
            b.setAttribute("aria-label",b.title);
            return b;
          };
          const remove = button(t("Lösen"),() => {
            if (!live() || !mount.contains(remove)) return;
            d.pins.splice(index,1);
            renderPins(Math.min(index,d.pins.length-1));
          });
          remove.dataset.pinRemove = "";
          remove.setAttribute("aria-label",t("%s lösen",name));
          row.append(actions(move(-1),move(1),remove));
        }
        list.append(row);
      }
      return list;
    }
    function renderPins(focus,step) {
      const available = data.choices.filter(item => !d.pins.includes(item.ref));
      pins.replaceChildren(pinHeading(d.pins.length));
      if (!choices.size) {
        pins.append(note(t("In diesem Modus hast du noch keine Erfolge zum Anheften.")));
        return;
      }
      pins.append(node("p","meta",t("Hefte bis zu drei Erfolge an. Sie sind auf deinem Profil in beiden Ligen sichtbar.")),
        pinList(d.pins,true));
      if (available.length && d.pins.length < 3) {
        const picker = node("select");
        picker.dataset.pinChoice = "";
        for (const [i,item] of available.entries()) picker.add(new Option(caption(item),String(i)));
        const description = node("p","meta");
        description.setAttribute("aria-live","polite");
        const describe = () => {
          const item = available[picker.selectedIndex];
          picker.title = item ? caption(item) : "";
          description.textContent = item ? (picker.title.length > 34 ? picker.title + " · " : "") + awardInfo(item) : "";
        };
        picker.addEventListener("change",describe);
        describe();
        const add = button(t("Anheften"),() => {
          if (!live() || !mount.contains(add) || d.pins.length >= 3) return;
          const item = available[picker.selectedIndex];
          if (!item || d.pins.includes(item.ref)) return;
          d.pins.push(item.ref);
          renderPins(d.pins.length-1);
        });
        add.dataset.pinAdd = "";
        pins.append(block("design-pin-picker",label(t("Erfolg auswählen"),picker),add),description);
      } else if (available.length) {
        pins.append(note(t("Löse einen Erfolg, um einen anderen anzuheften.")));
      } else {
        pins.append(node("p","meta",t("Weitere Erfolge findest du im Profil des anderen Spielmodus.")));
      }
      check();
      if (focus !== undefined) {
        const row = pins.querySelectorAll(".design-pin-item")[focus];
        const target = step && row?.querySelector('[data-pin-move="'+step+'"]:enabled');
        (target || row?.querySelector("[data-pin-move]:enabled, [data-pin-remove]") ||
          pins.querySelector("select"))?.focus();
      }
    }
    if (data.choices) renderPins();
    else if (data.pins.length) layout.append(node("strong","",t("Angeheftete Erfolge")),
      node("ul","design-pins",...data.pins.map(name => node("li","",name))));
    const foot = block("league-design-foot",invalid,inspect);
    function edit() {
      heading.textContent = t("Profil bearbeiten");
      mount.replaceChildren(title,columns,...(data.choices ? [pins] : []),foot);
    }
    function preview() {
      if (!live() || !mount.contains(inspect) || !valid(d)) return;
      const selection = {...d,order:[...d.order],motto:d.motto.trim(),bio:d.bio.trim()};
      if (d.pins) selection.pins = [...d.pins];
      const back = button(t("Weiter bearbeiten"),() => {
        if (!live() || !mount.contains(back)) return;
        edit();
        inspect.focus();
      });
      const confirm = node("input");
      confirm.type = "checkbox";
      confirm.dataset.designConfirm = "";
      confirm.setAttribute("aria-label",t("Veröffentlichung bestätigen"));
      const consent = node("label","league-guest-consent",confirm,
        node("span","",t("Ich bestätige die öffentlichen Angaben für BnG und Roper.")));
      const save = button(t("Profil speichern"),() => {
        if (!live() || !mount.contains(save) || !confirm.checked || same(original,selection)) return;
        save.disabled = true;
        confirm.checked = false;
        commit(selection);
      },"");
      save.dataset.designSave = "";
      save.disabled = true;
      confirm.addEventListener("change",() => { save.disabled = !confirm.checked || same(original,selection); });
      const banner = title.cloneNode(true);
      const h = banner.querySelector("h3");
      h.textContent = data.name;
      h.tabIndex = -1;
      banner.querySelector(".tag").textContent = t("Lokale Vorschau");
      if (selection.motto) banner.querySelector(".league-title").append(node("p","league-motto",selection.motto));
      const visible = block("league-design-card");
      visible.append(node("h4","subhead",t("Öffentliche Bereiche")));
      if (!selection.order.length) visible.append(note(t("Alle Bereiche sind ausgeblendet.")));
      for (const [i,key] of selection.order.entries()) {
        const area = block("design-preview-row",node("strong","",(i+1) + " · " + areas[key]));
        if (key === "about" && selection.bio) area.append(node("p","",selection.bio));
        visible.append(area);
      }
      const caution = block("league-design-card",node("h4","subhead",t("Profil speichern")));
      if (same(original,selection)) {
        caution.append(note(t("Keine Änderungen.")));
      } else {
        caution.append(note(t("Beim Speichern wird eine offene Profilvorschau im Portal verworfen.")));
        if (selection.pins && !sameList(selection.pins,original.pins)) {
          caution.append(node("p","meta",t("Der Trophäenschrank bleibt unverändert.")));
        } else if (data.pins.length) {
          caution.append(node("p","meta",t("Angeheftete Erfolge bleiben in ihrer Reihenfolge. Leere Plätze rücken ans Ende.")));
        }
        if (selection.order.some(key => !original.order.includes(key))) {
          caution.append(note(t("Auch vorhandene Inhalte der neu eingeblendeten Bereiche werden öffentlich.")));
        }
        caution.append(consent);
      }
      caution.append(actions(back,save));
      const featured = selection.pins ? [block("league-design-card",pinHeading(selection.pins.length),
        pinList(selection.pins,false))] : [];
      mount.replaceChildren(banner,...featured,block("league-design-columns",visible,caution));
      h.focus();
    }
    edit();
  }
  window.BngLeagueEditor = Object.freeze({build,valid,validPins,same});
})();
