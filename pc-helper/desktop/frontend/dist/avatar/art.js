// Same catalogue and pure SVG renderer in Node and in the editor. No user markup.
(function (root) {
'use strict';
const ink = '#241509', snow = '#fff', gold = '#ffca47', cream = '#fff2cf', wine = '#a02444';
const colors = {
    pink:['Rosa','#E8788A','#F7B3BF'], red:['Rot','#C8282D','#E4706F'],
    blue:['Blau','#5B9BE0','#A5CBF2'], yellow:['Gelb','#F2A50C','#FFD36B'],
    green:['Grün','#8FB05A','#C6DCA0'], coral:['Koralle','#FF855D','#ffc59e'],
    mint:['Minze','#49C69F','#94f2c5'], lilac:['Flieder','#AC8CE8','#d7c3fa'],
    lemon:['Zitrone','#ffda53','#fff5a6'], berry:['Beere','#cd5498','#ff9ecd'],
    sand:['Sand','#EBB381','#ffd7b3'], ice:['Eis','#81d4ed','#cefbff']
};
const dyes = {
    midnight:['Mitternacht','#272539'], chestnut:['Kastanie','#884128'], honey:['Honig','#ed9229'],
    pearl:['Perle','#f9edd6'], silver:['Silber','#adb9c8'], velvet:['Bordeaux',wine],
    tomato:['Zinnober','#e13d35'], ocean:['Ozean','#246cbb'], spruce:['Tanne','#126147'],
    plum:['Pflaume','#743c90'], sun:['Gold',gold], teal:['Türkis','#20a69c']
};
const path = (d,fill='none',w=3.4,stroke=ink) => `<path d="${d}" fill="${fill}" stroke="${stroke}" stroke-width="${w}"/>`;
const fill = (d,c) => path(d,c,0);
const line = (d,w=3.5,c=ink) => path(d,'none',w,c);
const oval = (x,y,a,b,c,w=0,s=ink) => `<ellipse cx="${x}" cy="${y}" rx="${a}" ry="${b}" fill="${c}" stroke="${s}" stroke-width="${w}"/>`;
const dot = (x,y,r,c,w,s) => oval(x,y,r,r,c,w,s);
const group = (t,d) => `<g transform="${t}">${d}</g>`;
const reflect = d => group('translate(120 0) scale(-1 1)',d);
const pair = d => d+reflect(d);
const shine = d => line(d,2.6,'#ffffff66');
const star = (x,y,r,c=gold) => group(`translate(${x} ${y}) scale(${r/10})`,path('M0 -10 3 -3 10 -3 5 2 6 9 0 6 -6 9 -5 2 -10 -3 -3 -3Z',c,2));
const many = (n,fn) => Array.from({length:n},(_,i)=>fn(i)).join('');
const pupil = (x,y,r=5.1) => oval(x,y,r,r*1.36,ink)+dot(x-1.6,y-3,1.7,snow);
const eye = (x=45,y=52,a=13.5,b=18.5,dx=2.5,dy=4,r) => oval(x,y,a,b,snow,3.6)+pupil(x+dx,y+dy,r);
const none = ['Ohne',()=> ''];
const eyes = {
    classic:['Klassisch',()=>eye()+eye(76,52,14,19,-2)],
    round:['Kulleraugen',()=>pair(eye(44,53,14.5,14.5,3,0))],
    gaze:['Seitenblick',()=>pair(oval(45,53,13,16,snow,3.6))+pupil(50,54)+pupil(80,54)],
    blink:['Zwinkern',()=>eye()+line('M64 58Q76 43 88 55M86 54l5 -4',4)],
    joy:['Glücklich',()=>pair(line('M32 57Q44 35 55 57',5))],
    focused:['Fokussiert',()=>pair(path('M32 45L57 49Q60 70 44 68Q31 67 32 45Z',snow)+pupil(48,57,4.6))],
    wonder:['Staunen',()=>pair(eye(44,51,14.8,19,1,0,3.6))],
    sleepy:['Müde',()=>pair(path('M31 51Q44 48 57 51C57 75 31 75 31 51Z',snow)+pupil(45,57,4.2)+line('M29 50H58',4))],
    ponder:['Grübeln',()=>eye(45,52,13,17,4,-6)+eye(76,52,12,15,4,-5)],
    gleam:['Sternblick',()=>pair(oval(45,52,13,17,snow,3.4)+star(45,52,10))]
};
const brow = d => line(d,5);
const brows = {
    classic:['Sanft',()=>brow('M29 29Q42 22 57 27M64 27Q79 22 91 29')],
    quirk:['Gentleman',()=>brow('M31 28Q42 19 55 25M65 29Q78 25 89 31')],
    arch:['Neugierig',()=>pair(brow('M30 29Q42 15 54 26'))],
    flat:['Entschlossen',()=>pair(brow('M30 28L54 30'))],
    storm:['Sturm',()=>pair(path('M26 22Q35 22 55 31L52 36Q33 31 26 22',ink,1))],
    doubt:['Skeptisch',()=>brow('M29 32L54 25M66 32Q80 22 91 25')],
    little:['Kurz',()=>pair(brow('M36 26L48 24'))],
    proud:['Stolz',()=>pair(brow('M26 25Q46 24 54 32'))],
    none
};
const mouths = {
    classic:['Lächeln',()=>line('M42 85Q60 99 79 83',5)],
    sly:['Verschmitzt',()=>line('M44 90Q62 104 77 87M75 87l5 1',4)],
    laugh:['Lachen',()=>path('M39 82Q60 87 81 82Q75 103 60 103Q44 103 39 82Z',ink)+fill('M49 97Q59 88 72 96Q60 106 49 97', '#fa7082')+fill('M43 85Q60 89 77 85L75 90Q60 94 45 90Z',snow)],
    oh:['Überrascht',()=>oval(60,92,8,10,ink)+oval(61,97,4,2.6,'#fe8896')],
    grin:['Grinsen',()=>path('M36 81Q56 88 83 79Q61 114 36 81Z',snow)+line('M60 87v6',2)],
    stern:['Ernst',()=>line('M46 92H74',4.4)],
    thought:['Nachdenklich',()=>line('M53 94Q61 86 74 91',4.5)],
    cheeky:['Frech',()=>path('M43 85Q57 90 78 81Q67 104 43 85Z',ink)+path('M57 93Q65 89 72 92C77 104 60 106 57 93Z','#f95576',2.5)],
    frown:['Enttäuscht',()=>line('M43 94Q60 78 77 94',4.5)],
    whistle:['Pfeifen',()=>line('M55 84Q71 87 59 90Q69 98 54 96',4)],
    smug:['Selbstsicher',()=>line('M47 89Q59 97 73 87',4)+line('M75 85l3 3',2.6)],
    beam:['Strahlen',()=>path('M41 84Q60 91 79 84C81 103 39 103 41 84',snow)+line('M43 91Q60 96 77 91',1.9)],
    unsure:['Unsicher',()=>line('M45 92Q50 86 58 92T75 90',4)]
};

// Hair at the temples stays visible under a hat. The crown is drawn only on bare heads.
const hair = {
    none,
    wave:['Tolle','M19 34Q6 10 30 4Q46 -13 84 -8L76 -2Q110 -4 99 34Q89 17 65 15Q22 11 19 34Z','M30 9Q49 -4 67 1'],
    punk:['Stacheln','M19 34L8 8L31 13L20 -9L45 4L52 -19L68 0L91 -13L86 6L110 1L100 35Q60 -3 19 34Z','M46 11L53 -2'],
    bob:['Bob','M11 53Q7 -4 55 -5Q110 -9 109 53L97 38L90 20Q68 14 60 8Q45 18 26 22Z','M20 23Q26 2 49 2'],
    part:['Scheitel','M18 37Q8 6 45 4Q78 -17 100 12L102 35Q90 12 78 12Q60 25 28 20Z','M34 13Q58 12 75 3'],
    curl:['Locken','M19 36Q0 33 11 15Q6 0 26 1Q36 -15 53 -7Q70 -18 82 -6Q108 -9 105 12Q117 30 99 36L90 19Q77 25 69 14Q56 25 45 15Q26 25 24 20Z','M21 12Q27 5 34 11M48 3Q55 -3 60 3'],
    crest:['Irokese','M41 15L36 -7L47 -1L53 -19L62 -8L76 -21L77 0L86 -2L77 16Q59 8 41 15Z','M57 4L68 -7'],
    swoop:['Strähne','M20 34Q1 7 45 1Q80 -10 92 -17Q100 0 83 10Q64 21 34 17Z','M25 12Q42 3 64 5'],
    tuft:['Wirbel','M28 20Q18 3 36 3Q45 2 46 -11Q60 -11 65 1Q72 -10 86 -4L81 5Q99 7 93 22Q60 5 28 20Z','M44 10Q52 7 53 0']
};
function haircut(c,tint) {
    if(c.hair==='none') return {};
    const [,d,light]=hair[c.hair];
    const locks = {
        wave: 'M17 54Q6 28 29 16Q22 36 17 54Z',
        punk: 'M16 52L7 26L15 30L13 16L27 18Z',
        bob: 'M10 56Q6 27 24 14L19 56Z',
        part: 'M16 43Q10 26 26 17L25 31Z',
        curl: 'M17 51Q3 49 9 37Q0 22 24 16Q31 24 22 34Q27 45 17 51Z',
        crest: 'M19 35L12 25L21 23L23 17L29 20Z',
        swoop: 'M15 50Q8 10 35 16Q23 30 15 50Z',
        tuft: 'M17 48L8 37L15 35L8 26L22 17L27 21Z'
    };
    const temples=pair(path(locks[c.hair],tint,2.7));
    const back=c.hair==='bob'?path('M17 27Q5 48 9 79H111Q116 48 103 27Z',tint):'';
    return {back,front:temples+(c.hat==='none'?path(d,tint)+shine(light):'')};
}
const brim = (t,band) => path('M26 4Q60 -2 94 4L96 16H24Z',band)+
    path('M14 11Q60 17 106 11Q107 22 60 20Q13 22 14 11Z',t)+shine('M22 15l12 1');
const hats = {
    none,
    bowler:['Bowler',(t,b)=>path('M25 12C23 -10 33 -24 60 -24S97 -10 95 12Z',t)+shine('M35 -6Q39 -16 51 -17')+brim(t,b)],
    top:['Zylinder',(t,b)=>path('M29 14L20 -22Q60 -28 100 -22L91 14Z',t)+shine('M30 -16L33 -3')+brim(t,b)],
    cap:['Basecap',(t,b)=>dot(59,-10,5,b,3)+path('M20 21Q23 -12 61 -10Q92 -7 100 16Z',t)+line('M60 -9Q42 -2 44 12',2)+path('M28 13Q109 1 127 15Q118 23 79 18L18 23Z',b)+star(72,1,7)],
    pirate:['Freibeuter',(t,b)=>path('M18 26Q0 21 -1 1Q21 11 34 -9Q58 -35 86 -9Q100 9 121 1Q117 22 101 26Q60 9 18 26Z',t)+line('M9 12Q16 21 38 14M82 14Q105 21 111 12',3,b)+dot(60,-3,11,cream,2)+pair(dot(56,-4,2.7,ink))+line('M55 3L55 6M60 3V7M65 3V6',2)],
    crown:['Krone',(t,b)=>path('M23 19L10 -11L37 1L60 -20L83 1L110 -11L97 19Q60 13 23 19Z',t)+pair(dot(10,-11,4,gold,2.5))+dot(60,-20,4,gold,2.5)+path('M54 3L60 -5L66 3L60 11Z',b,2)+pair(dot(33,9,3,cream,2))],
    viking:['Nordwind',(t,b)=>pair(path('M29 4Q5 9 0 -19Q-13 12 23 20Z',cream))+path('M20 16Q25 -14 60 -14Q96 -14 100 16Z',t)+path('M55 -13H65L68 14H52Z',b,2.4)+path('M17 12Q60 5 103 12V23Q60 15 17 23Z',b)+many(5,i=>dot(24+18*i,14+Math.abs(2-i),2,ink))],
    west:['Western',(t,b)=>path('M24 14Q30 -23 40 -19Q59 -10 78 -19Q95 -23 97 14Z',t)+path('M26 1H94L97 14H23Z',b,2)+path('M-4 0Q60 27 124 0Q123 26 94 20Q60 16 24 20Q-4 23 -4 0Z',t)+star(60,8,10)],
    band:['Stirnband',(t,b)=>path('M20 23Q-10 8 -7 37L14 30L-3 48Q13 48 23 34Z',b)+path('M17 33L24 16Q60 -4 96 16L103 33Q60 6 17 33Z',t)+line('M26 22Q60 5 94 22',3,b)],
    santa:['Weihnachten',t=>path('M21 16Q36 -27 95 -19Q118 -17 116 10Q98 -7 95 18Z',t)+path('M19 24Q11 18 21 10Q60 -1 99 10Q109 18 101 24Q60 13 19 24Z',snow)+dot(114,15,11,snow,3)],
    music:['Kopfhörer',(t,b)=>line('M10 49C5 -19 115 -19 110 49',12)+line('M10 49C5 -19 115 -19 110 49',6,t)+pair(oval(14,55,11,21,t,3.6)+oval(12,55,5,12,b,2))],
    sailor:['Matrose',(t,b)=>path('M24 14Q-2 0 24 -9Q61 -25 96 -9Q122 0 96 14Z',t)+path('M23 8H97V19H23Z',b)+line('M60 -12V4M54 -7H66M51 -1Q60 9 69 -1',2.8)],
    knit:['Bommel',(t,b)=>dot(60,-15,10,b,3)+path('M21 13Q25 -11 60 -10Q95 -11 99 13Z',t)+pair(line('M44 9Q42 -2 51 -8',2))+path('M19 22V10Q60 2 101 10V22Q60 14 19 22Z',b)+many(8,i=>line(`M${25+i*10} 12v4`,1.7))],
    chef:['Küchenchef',t=>path('M26 21L23 6C0 7 2 -20 30 -14C38 -28 74 -27 80 -15C108 -25 124 6 97 7L94 21Q60 14 26 21Z',t)+line('M29 12Q60 6 91 12M47 8L43 -1M71 7L74 -3',2.5)],
    beret:['Baskenmütze',(t,b)=>line('M45 -7L39 -16',6)+path('M22 26Q-3 27 3 10Q15 -10 49 -10Q98 -13 104 17Z',t)+path('M20 28L23 19Q51 8 98 10L102 20Q60 14 20 28Z',b)+star(78,0,7)],
    safari:['Safari',(t,b)=>path('M18 16Q30 -15 60 -14Q94 -14 102 16Z',t)+pair(dot(44,0,3,b,2))+line('M29 9H91',7,b)+path('M-1 20Q60 -1 121 20L115 26Q60 10 5 26Z',t)],
    wizard:['Zauberhut',(t,b)=>path('M16 18L53 -21L88 -21L101 -5L74 -10L94 12L121 24Q60 11 -1 24Z',t)+star(57,-5,10,b)+star(79,6,5)+line('M28 13Q60 5 92 13',3,b)]
};
const rings = (d,t) => line(d,5.6)+line(d,2.6,t);
const bridge = 'M59 54Q60 51 61 54M17 49L27 52M93 52L103 49';
const glasses = {
    none,
    round:['Lesebrille',t=>rings(bridge,t)+pair(dot(43,54,17,'none',5.5,ink)+dot(43,54,17,'#ffffff12',2.7,t)+shine('M31 49L37 43'))],
    mono:['Monokel',t=>rings('M94 57Q111 79 92 96',t)+dot(77,52,19,'none',6,ink)+dot(77,52,19,'none',3,t)],
    patch:['Augenklappe',t=>line('M21 32L96 69',4)+path('M61 41Q80 32 94 43Q95 77 72 68Q61 65 61 41Z',t)+shine('M69 45L76 43')],
    sun:['Sonnenbrille',t=>line(bridge,5)+pair(path('M22 39Q41 36 58 41Q59 72 38 68Q24 66 22 39Z','#222038',4)+line('M26 41L55 42',3,t)+shine('M30 56l11 -11M37 58l10 -10'))],
    reader:['Eckig',t=>rings(bridge,t)+pair(rings('M25 41H57V65Q40 72 25 65Z',t))],
    heart:['Herzchen',t=>line(bridge)+pair(path('M43 69Q13 51 26 39Q35 32 43 44Q54 31 59 44Q64 54 43 69Z',t,3)+shine('M29 46L33 42'))],
    aviator:['Pilot',t=>line(bridge)+pair(path('M26 45Q35 36 56 40C59 68 20 85 26 45Z','#316a82',4)+line('M29 46L53 43',3,t)+shine('M33 55L40 48'))],
    visor:['Visier',t=>path('M16 43Q62 34 104 43L100 66L66 69L60 62L54 69L20 66Z',t)+path('M22 48Q60 41 98 48L94 59H26Z','#2d2946',2)+line('M29 52L86 51',3,'#9df4ff')],
    cat:['Katzenauge',t=>rings(bridge,t)+pair(rings('M17 35Q28 75 48 68Q59 65 58 43Z',t))],
    sport:['Schwimmbrille',t=>line(bridge,7)+pair(oval(43,55,17,12,'none',7,ink)+oval(43,55,17,12,'#39a8e973',3.8,t)+shine('M33 51L38 49'))]
};
const beards = {
    none,
    handle:['Gentleman',t=>pair(path('M60 78C52 65 40 90 26 72C26 88 52 88 60 78Z',t,2.7)+shine('M46 79L52 76'))],
    brush:['Bürste',t=>path('M44 74L76 74L81 83H39Z',t,2.5)+line('M46 80V82M53 80V82M70 80V82',2)],
    curl:['Kaiser',t=>pair(path('M60 79Q52 68 40 78C23 89 17 66 33 73C22 58 8 82 29 86Q42 89 60 79Z',t,2.5))],
    pencil:['Bleistift',t=>pair(path('M58 74Q46 72 34 81L56 78Z',t,2))],
    goatee:['Kinnbart',t=>path('M48 100Q60 104 72 100L68 111L60 117L52 111Z',t,2.6)],
    side:['Koteletten',t=>pair(path('M17 59L28 69L32 84L41 94Q19 95 17 59Z',t,3))],
    full:['Seebär',t=>path('M17 67Q32 103 60 101Q88 103 103 67Q105 108 80 111L66 118L60 113L54 118L40 111Q15 108 17 67Z',t,3)],
    tuft:['Fliege am Kinn',t=>path('M53 99Q60 102 67 99L60 110Z',t,2.4)],
    horseshoe:['Hufeisen',t=>path('M34 93Q32 72 54 74H66Q88 72 86 93L79 91Q76 79 60 81Q43 79 41 91Z',t,2.7)],
    fork:['Musketier',t=>pair(path('M60 76Q47 70 34 85L60 79Z',t,2.3))+path('M49 101Q60 105 71 101L66 116L60 110L54 116Z',t,2.6)]
};
const band = (t,b) => path('M28 100Q60 114 92 100L97 114Q60 128 23 114Z',t)+line('M31 111Q60 121 89 111',3,b);
const necks = {
    none,
    bow:['Fliege',t=>pair(path('M30 99L60 106L46 121Z',snow,2.7))+pair(path('M58 110Q33 94 36 111Q33 128 58 116Z',t,3)+line('M44 111L53 113',2))+oval(60,113,6,7,t,2.8)],
    scarf:['Schal',(t,b)=>path('M76 109L99 107L109 122H82Z',t)+band(t,b)],
    tie:['Krawatte',t=>pair(path('M37 99L60 107L46 119Z',cream,3))+path('M52 106H68L64 113L70 122H50L56 113Z',t,2.6)],
    collar:['Kragen',t=>pair(path('M26 97Q36 104 59 108L45 121L34 112L20 113Z',t,3))],
    medal:['Medaille',t=>pair(path('M32 101L45 102L60 112L54 117Z',t,2.4))+dot(60,114,9,gold,2.8)+star(60,114,5,cream)],
    pearls:['Perlen',t=>many(9,i=>dot(28+i*8,112-0.72*(i-4)**2,5,t,2))],
    cape:['Umhang',t=>pair(path('M19 87Q32 105 60 108L36 119L29 111L12 114Z',t))+dot(60,111,7,gold,3)],
    ruff:['Halskrause',t=>path('M26 96Q60 118 94 96Q112 112 91 111Q87 126 75 115Q60 130 45 115Q33 126 29 111Q8 112 26 96Z',t,3)],
    kerchief:['Halstuch',t=>path('M24 97Q60 116 96 97L60 123Z',t,3)+line('M41 108L61 116L73 110',2,cream)],
    chain:['Kette',t=>many(9,i=>oval(28+i*8,114-0.74*(i-4)**2,6,4,'none',5,ink)+oval(28+i*8,114-0.74*(i-4)**2,6,4,'none',2.4,t))]
};
// Background and frames use a 160-unit canvas. No IDs or external SVG references.
const tile = (c,r=26,w=0,s=ink) => `<rect x="6" y="6" width="148" height="148" rx="${r}" fill="${c}" stroke="${s}" stroke-width="${w}"/>`;
const orbit = (n,fn) => many(n,i=>group(`rotate(${i*360/n} 80 80)`,fn(i)));
const sky = {
    none,
    sun:['Sonne',()=>dot(80,80,74,gold)+orbit(12,()=>fill('M80 80L71 8L89 8Z','#f29c14'))],
    sea:['Wellen',()=>tile('#95d5ff')+many(4,i=>group(`translate(0 ${80+i*15})`,fill('M6 0Q22 -22 43 0T80 0T117 0T154 0V4Q136 24 117 4T80 4T43 4T6 4Z','#266aae')))],
    night:['Nachthimmel',()=>tile('#292552')+many(25,i=>star(17+(37*i)%128,20+(i*71)%120,2+i%5,cream))],
    grid:['Karo',()=>tile('#3a8b74')+many(6,i=>line(`M${20+24*i} 17v126M17 ${20+24*i}h126`,6,'#ffffff36'))],
    dots:['Konfetti',()=>tile('#ffe5ac')+many(31,i=>dot(16+(i*41)%127,17+(i*29)%125,4,['#d63b44','#488cc9','#7aa958'][i%3]))],
    cheese:['Käse',()=>tile('#ffa917')+many(12,i=>dot(18+(i*53)%124,21+(i*23)%118,5+i%6,'#c37a19',2,cream))],
    rings:['Zielscheibe',()=>many(7,i=>dot(80,80,74-i*10,i%2?cream:'#ca3c40'))],
    dawn:['Morgengrauen',()=>tile('#f57c69')+dot(80,66,53,'#ffd66c')+fill('M6 116L36 68L75 95L124 66L154 117V124H6Z','#884676')],
    heart:['Herz',()=>path('M80 149C-48 65 24 -36 80 37C136 -36 208 65 80 149Z','#d73261',3)],
    ice:['Eisblume',()=>dot(80,80,73,'#44b6da')+orbit(8,()=>line('M80 12V80M65 18L80 31L95 18',5,cream))],
    flash:['Blitz',()=>tile('#6139a2')+fill('M81 10H121L86 57L146 43L53 150L72 91L12 103Z',gold)],
    pitch:['Spielfeld',()=>tile('#70a751')+line('M18 18H142V142H18ZM18 80H142',3,cream)+dot(80,80,26,'none',3,cream)]
};
const frames = {
    none,
    classic:['Tusche',()=>tile('none',26,7)],
    gold:['Doppelgold',()=>tile('none',25,10)+tile('none',25,4,gold)],
    dashed:['Naht',()=>`<g stroke-dasharray="6 8">${tile('none',18,5)}</g>`],
    corner:['Fotoecken',()=>orbit(4,()=>path('M5 49V5H49L36 17H17V36Z',gold,3))],
    rivet:['Nieten',()=>tile('none',16,8)+orbit(4,()=>dot(12,12,7,'#bacada',3)+line('M10 14L14 10',2))],
    stamp:['Briefmarke',()=>orbit(4,()=>many(11,i=>dot(10+i*13,7,4,cream,2)))],
    braid:['Kordel',()=>tile('none',28,9)+`<g stroke-dasharray="4 6">${tile('none',28,5,'#f0b855')}</g>`],
    sparkle:['Sternchen',()=>tile('none',22,4)+orbit(4,()=>star(12,12,11))]
};
const sections = {
    skin:['Körper',colors], eyes:['Augen',eyes], brow:['Brauen',brows], mouth:['Mund',mouths],
    hair:['Frisur',hair,'hairColor'], hat:['Hut',hats,'hatColor','trim'], glasses:['Brille',glasses,'lensColor'],
    beard:['Bart',beards,'beardColor'], neck:['Hals',necks,'neckColor','trim'],
    bg:['Kulisse',sky], frame:['Rahmen',frames]
};
const pigments = ['hairColor','hatColor','trim','lensColor','beardColor','neckColor'];
const schema = Object.fromEntries([...Object.entries(sections).map(([k,v])=>[k,v[1]]),...pigments.map(k=>[k,dyes])]);
function base(name='') {
    const i = [...name].reduce((a,x)=>(a+x.codePointAt(0))%5,0);
    return { v:1,skin:Object.keys(colors)[i],eyes:'classic',brow:'classic',mouth:'classic',hair:'none',
        hat:'none',glasses:'none',beard:'none',neck:'none',bg:'none',frame:'none',
        hairColor:'chestnut',hatColor:'midnight',trim:'spruce',lensColor:'sun',beardColor:'midnight',neckColor:'velvet' };
}
function valid(c) {
    return c!==null && typeof c==='object' && !Array.isArray(c) && Object.hasOwn(c,'v') && c.v===1 &&
        Object.keys(c).length===Object.keys(schema).length+1 && Object.entries(schema).every(([k,map])=>
            Object.hasOwn(c,k) && typeof c[k]==='string' && Object.hasOwn(map,c[k]));
}
const moods = {
    Freundlich:['classic','quirk','sly'], Begeistert:['gleam','arch','laugh'],
    Nachdenklich:['ponder','doubt','thought'], Skeptisch:['gaze','doubt','unsure'],
    Ernst:['focused','flat','stern'], Überrascht:['wonder','arch','oh'],
    Stolz:['round','proud','smug'], Amüsiert:['blink','quirk','laugh']
};
const monty = Object.fromEntries(Object.entries(moods).map(([label,[eyes,brow,mouth]])=>[label,{
    ...base(),eyes,brow,mouth,hat:'bowler',glasses:'round',beard:'handle',neck:'bow'
}]));
function random(rng=Math.random) {
    const pick = array => array[Math.floor(rng()*array.length)];
    const c=base();
    for(const [k,m] of Object.entries(schema)) c[k]=pick(Object.keys(m));
    for(const [k,p] of Object.entries({hat:.28,glasses:.52,beard:.5,neck:.23,bg:.35,frame:.65})) if(rng()<p) c[k]='none';
    if(c.hat!=='none' && rng()<.7) c.hair='none';
    if(c.hair!=='none') c.beardColor=c.hairColor;
    if(c.trim===c.hatColor) c.trim=c.hatColor==='sun'?'ocean':'sun';
    if(c.hat==='santa') c.hatColor='tomato';
    if(c.hat==='crown') c.hatColor='sun';
    if(c.hat==='chef') c.hatColor='pearl';
    return c;
}
function render(c,{transparent=false}={}) {
    if(!valid(c)) throw new TypeError('Ungültige Avatar-Auswahl');
    const [,skin,cheek]=colors[c.skin];
    const tint=k=>dyes[c[k]][1];
    const draw=k=>{ const [,map,a,b]=sections[k]; return map[c[k]][1](a&&tint(a),b&&tint(b)); };
    const cut=haircut(c,tint('hairColor'));
    const face = path('M60 10C90 10 104 36 103 64C102 94 86 111 60 111C34 111 18 94 17 64C16 36 30 10 60 10Z',skin,5)
        + pair(oval(33,79,9,5.4,cheek));
    const beard=c.beard!=='none';
    const mouth=beard?group('translate(12 20) scale(.8)',draw('mouth')):draw('mouth');
    const crown=c.hat==='music'?'':group('translate(0 -3)',draw('hat'));
    const headphones=c.hat==='music'?draw('hat'):'';
    const head=(cut.back||'')+face+(cut.front||'')+crown+draw('eyes')+draw('brow')
        +mouth+draw('glasses')+draw('beard')+draw('neck')+headphones;
    const hat=c.hat!=='none'||c.hair!=='none', low=c.neck!=='none'||beard;
    const inset=c.frame!=='none' ? .91 : 1;
    const scale=inset*(hat ? (low ? .98 : 1.02) : low ? 1.22 : 1.33);
    const body=group(`translate(80 80) scale(${scale}) translate(-60 -${hat?low?47:42:low?66:60})`,head);
    return `<svg xmlns="http://www.w3.org/2000/svg" width="512" height="512" viewBox="0 0 160 160" stroke-linejoin="round" stroke-linecap="round">${transparent?'':draw('bg')}${body}${draw('frame')}</svg>`;
}
// Only cosmetics are exposed. A future entitlement filter belongs at the write boundary.
const api={sections,dyes,base,valid,monty,random,render};
if(typeof module==='object') module.exports=api;
else root.W2Avatar=api;
})(globalThis);
