"use strict";
const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

// Exercise the desktop catalog without a browser, Wails, or a network.
function load(lang) {
  const context = vm.createContext({
    localStorage:{getItem:()=>lang}, NodeFilter:{SHOW_TEXT:4}, Option:class {},
    document:{documentElement:{}, createTreeWalker:()=>({nextNode:()=>null}),
      querySelectorAll:()=>[], getElementById:()=>({add(){}}), addEventListener(){}}
  });
  context.window = context;
  for (const file of ["messages.js","locale.js"]) {
    vm.runInContext(fs.readFileSync(path.join(__dirname,"../dist",file),"utf8"),context,{filename:file});
  }
  return context.BngLocale;
}

const cases = [
  ["de","Gewertet",
    [[1],"Spieler","Remis","Sekunde","Versuch","Sieg","Niederlage"],
    [[0,2,5,22],"Spieler","Remis","Sekunden","Versuche","Siege","Niederlagen"]],
  ["en","Rated",
    [[1],"player","Draw","second","attempt","Win","Loss"],
    [[0,2,5,22],"players","Draws","seconds","attempts","Wins","Losses"]],
  ["pl","Rankingowa",
    [[1],"gracz","Remis","sekunda","próba","Wygrana","Przegrana"],
    [[2,3,4,22,23,24,102],"gracze","Remisy","sekundy","próby","Wygrane","Przegrane"],
    [[0,5,11,12,13,14,21,25,101,112],"graczy","Remisów","sekund","prób","Wygranych","Przegranych"]],
  ["es","Con puntuación",
    [[1],"jugador","Empate","segundo","intento","Victoria","Derrota"],
    [[0,2,5,22],"jugadores","Empates","segundos","intentos","Victorias","Derrotas"]],
  ["fr","Classée",
    [[0,1],"joueur","Match nul","seconde","tentative","Victoire","Défaite"],
    [[2,5,22],"joueurs","Matchs nuls","secondes","tentatives","Victoires","Défaites"]]
];

for (const [lang,rated,...forms] of cases) {
  test(lang+" counts players, wins, losses, draws, seconds and delivery attempts", () => {
    const locale = load(lang);
    assert.equal(locale.lang,lang);
    assert.equal(locale.text("Gewertet"),rated);
    assert.equal(locale.text("Community"),"Community");
    for (const [numbers,players,draws,seconds,attempts,wins,losses] of forms) for (const n of numbers) {
      assert.equal(locale.count(n,"Spieler"),n+" "+players);
      assert.equal(locale.count(n,"Sieg"),n+" "+wins);
      assert.equal(locale.count(n,"Niederlage"),n+" "+losses);
      assert.equal(locale.count(n,"Remis"),n+" "+draws);
      assert.equal(locale.count(n,"Sekunde"),n+" "+seconds);
      for (const prefix of ["Vom Portal angenommen","Meldung gespeichert, Übertragung ausstehend"]) {
        assert.equal(locale.text(prefix+" · "+n+" Versuch(e)"),locale.text(prefix)+" · "+n+" "+attempts);
      }
    }
    assert.equal(locale.text("Nora · 1 Versuch(e)"),"Nora · 1 Versuch(e)");
  });
}
