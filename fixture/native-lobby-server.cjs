'use strict';

const net = require('node:net');
const assert = require('node:assert/strict');

const args = process.argv.slice(2);
const previewIndex = args.indexOf('--preview-host');
const preview = previewIndex !== -1;
if (preview) args.splice(previewIndex, 1);
const aliasIndex = args.indexOf('--four-alias');
const fourAlias = aliasIndex !== -1;
if (fourAlias) args.splice(aliasIndex, 1);
const stallIndex = args.indexOf('--stall-login');
const stallLogin = stallIndex !== -1;
if (stallLogin) args.splice(stallIndex, 1);
let stalled = false;
const port = args.length === 0 ? 17129 : Number(args[1]);
if ((args.length !== 0 && (args.length !== 2 || args[0] !== '--port')) ||
    !Number.isInteger(port) || port < 1 || port > 65535 || [preview, fourAlias, stallLogin].filter(Boolean).length > 1) {
    console.error('Usage: node native-lobby-server.cjs [--port 17129] [--preview-host | --four-alias | --stall-login]');
    process.exit(1);
}

function ints(...values) {
    const bytes = Buffer.alloc(values.length * 4);
    values.forEach((value, index) => bytes.writeInt32LE(value, index * 4));
    return bytes;
}

function row(id, name, type, access = 1, data = null) {
    const nickname = Buffer.alloc(20);
    Buffer.from(name).copy(nickname);
    const session = Buffer.alloc(50);
    ints(0x17171717, 0x02010101).copy(session);
    Buffer.from([16, 49, 49, type, access, 1]).copy(session, 8);
    if (data === null) return Buffer.concat([ints(350, 0x302, id), nickname, session]);
    return Buffer.concat([ints(350, 0x362, id, data.length), data, nickname, session]);
}

function readPacket(bytes) {
    if (bytes.length < 8) return null;
    const code = bytes.readInt32LE(0);
    const flags = bytes.readUInt32LE(4);
    assert.equal(flags & ~0x7ff, 0);
    assert.equal(Boolean(flags & 0x20), Boolean(flags & 0x40));
    const values = {};
    let offset = 8;
    for (const bit of [0, 1, 2, 3, 4, 10]) {
        if (!(flags & (1 << bit))) continue;
        if (bytes.length < offset + 4) return null;
        values[bit] = bytes.readInt32LE(offset);
        offset += 4;
    }
    let data = Buffer.alloc(0);
    if (flags & 0x20) {
        if (bytes.length < offset + 4) return null;
        const length = bytes.readInt32LE(offset);
        assert(length >= 0 && length <= 4096);
        offset += 4;
        if (bytes.length < offset + length) return null;
        data = bytes.subarray(offset, offset + length);
        offset += length;
    }
    if (flags & 0x80) offset += 4;
    let name = Buffer.alloc(0);
    if (flags & 0x100) {
        if (bytes.length < offset + 20) return null;
        name = bytes.subarray(offset, offset + 20);
        const zero = name.indexOf(0);
        if (zero !== -1) name = name.subarray(0, zero);
        offset += 20;
    }
    let session = Buffer.alloc(0);
    if (flags & 0x200) {
        session = bytes.subarray(offset, offset + 50);
        offset += 50;
    }
    if (bytes.length < offset) return null;
    return {code, flags, values, data, name, session, size: offset};
}

let nextUserId = 15;
let nextGameId = 100;
const clients = new Set();
const roomPlayers = new Map();
const offers = new Map();

const server = net.createServer(socket => {
    const userId = nextUserId++;
    const bngRoom = 73;
    const spareRoom = 74;
    const createdRoom = 1000 + userId;
    const lockedGame = 33;
    const previewGame = 34;
    let hold = false;
    let nickname = null;
    let newRoomName = null;
    let ownedGameId = 0;
    let inRoom = 0;
    let pending = Buffer.alloc(0);
    clients.add(socket);
    socket.setNoDelay(true);

    function list(rows) {
        socket.write(Buffer.concat([...rows, ints(351, 0)]));
    }

    function handle(packet) {
        console.log('RX ' + packet.code);
        const reply = (error = 0) => socket.write(ints(packet.code + 1, 0x80, error));
        if (packet.code === 600) {
            assert.equal(packet.flags, 0x372);
            assert(packet.name.length > 0);
            if (stallLogin && !stalled) {
                hold = stalled = true;
                console.log('LOGIN held');
                return;
            }
            nickname = Buffer.from(packet.name);
            socket.write(ints(601, 0x82, userId, 0));
            return;
        }
        assert(nickname !== null);
        switch (packet.code) {
            case 200: {
                assert.equal(packet.values[4], 0);
                const rooms = [
                    row(bngRoom, 'Fixture BnG', 1, 1, Buffer.from([0])),
                    row(spareRoom, 'Fixture Empty', 1, 1, Buffer.from([0]))
                ];
                if (newRoomName !== null) rooms.push(row(createdRoom, newRoomName, 1));
                list(rooms);
                break;
            }
            case 400: {
                assert.equal(packet.values[2], inRoom);
                assert.equal(packet.values[4], 0);
                const players = [row(userId, nickname, 5)];
                for (const [id, player] of roomPlayers) {
                    if (id !== userId && player.roomId === inRoom) players.push(row(id, player.name, 5));
                }
                if (inRoom === bngRoom) players.push(row(31, 'Fixture PC', 5));
                if (preview && inRoom === bngRoom) players.push(row(32, 'LocalA', 5));
                list(players);
                break;
            }
            case 500: {
                assert.equal(packet.values[2], inRoom);
                assert.equal(packet.values[4], 0);
                const games = [];
                if (inRoom === bngRoom) games.push(row(lockedGame, 'Locked practice', 4, 2, Buffer.from('Fixture PC\0')));
                if (preview && inRoom === bngRoom) {
                    games.push(row(previewGame, 'PC preview', 4, 1, Buffer.from('LocalA\0')));
                }
                for (const [id, offer] of offers) {
                    if (offer.roomId === inRoom) games.push(row(id, offer.name, 4, offer.access, offer.relayName));
                }
                list(games);
                break;
            }
            case 700:
                assert.equal(packet.flags, 0x372);
                assert(packet.name.length > 0);
                if (newRoomName !== null) socket.write(ints(701, 0x82, 0, 1));
                else {
                    newRoomName = Buffer.from(packet.name);
                    socket.write(ints(701, 0x82, createdRoom, 0));
                }
                break;
            case 800: {
                assert.equal(packet.values[10], userId);
                const target = packet.values[2];
                if (target === ownedGameId && ownedGameId !== 0) {
                    reply();
                    break;
                }
                if (target !== bngRoom && target !== spareRoom && (target !== createdRoom || newRoomName === null)) {
                    reply(1);
                    break;
                }
                inRoom = target;
                roomPlayers.set(userId, {roomId: inRoom, name: nickname, socket});
                reply();
                break;
            }
            case 900:
                assert.equal(packet.values[10], userId);
                assert.equal(packet.values[2], inRoom);
                if (inRoom === createdRoom) newRoomName = null;
                inRoom = 0;
                roomPlayers.delete(userId);
                reply();
                break;
            case 1200: {
                assert.equal(packet.flags, 0x376);
                assert.equal(packet.values[1], 0);
                assert.equal(packet.values[2], inRoom);
                assert.equal(packet.values[4], 0x800);
                assert.equal(packet.session[11], 4);
                assert(packet.session[12] === 1 || packet.session[12] === 2);
                assert(packet.name.length > 0);
                assert(packet.data.equals(Buffer.concat([nickname, Buffer.from([0])])));
                if (ownedGameId !== 0 || inRoom === 0) {
                    socket.write(ints(1201, 0x82, 0, 1));
                    break;
                }
                // Model a lobby replacing only the advertised game title.
                // The client must send its normal marker and real relay name.
                let title = packet.name;
                if (fourAlias) {
                    assert.equal(nextGameId, 100);
                    assert.equal(inRoom, bngRoom);
                    assert.equal(packet.session[12], 2);
                    assert(nickname.equals(Buffer.from('LocalA')));
                    assert(packet.name.equals(Buffer.from('2T LocalA')));
                    title = nickname;
                    console.log('ALIAS protected 2T LocalA -> LocalA');
                }
                ownedGameId = nextGameId++;
                offers.set(ownedGameId, {
                    roomId: inRoom, name: Buffer.from(title),
                    relayName: Buffer.from(packet.data), access: packet.session[12]
                });
                socket.write(ints(1201, 0x82, ownedGameId, 0));
                const name = Buffer.alloc(20);
                title.copy(name);
                const announce = Buffer.concat([
                    ints(1200, 0x376, ownedGameId, inRoom, 0x800, packet.data.length),
                    packet.data, name, packet.session
                ]);
                for (const client of clients) {
                    if (client !== socket) client.write(announce);
                }
                break;
            }
            case 1300: {
                assert.equal(packet.values[0], userId);
                if (packet.data.subarray(0,4).equals(Buffer.from('PRV:'))) {
                    assert.equal(packet.flags, 0x69);
                    const prefix = Buffer.concat([Buffer.from('PRV:[ '),nickname,Buffer.from(' ]  ')]);
                    assert(packet.data.subarray(0,prefix.length).equals(prefix));
                    const target = packet.values[3];
                    const dest = roomPlayers.get(target);
                    if (!dest || !inRoom || dest.roomId !== inRoom || dest.socket === socket) {
                        reply(1);
                        break;
                    }
                    dest.socket.write(Buffer.concat([ints(1300, 0x69, userId, target, packet.data.length),packet.data]));
                    reply();
                    break;
                }
                assert.equal(packet.values[3], inRoom);
                const prefix = Buffer.concat([Buffer.from('GRP:[ '), nickname, Buffer.from(' ]  ')]);
                assert(packet.data.subarray(0, prefix.length).equals(prefix));
                reply();
                if (inRoom === bngRoom) {
                    const message = Buffer.from('GRP:[ Fixture PC ]  Local reply received.\0');
                    socket.write(Buffer.concat([ints(1300, 0x69, 31, inRoom, message.length), message]));
                }
                break;
            }
            case 1326: {
                assert.equal(packet.flags, 1);
                const target = packet.values[0];
                const offer = offers.get(target);
                let alias = null;
                if (target === lockedGame && inRoom === bngRoom) alias = Buffer.from('Fixture PC\0');
                if (preview && target === previewGame && inRoom === bngRoom) alias = Buffer.from('LocalA\0');
                if (offer && offer.roomId === inRoom) alias = offer.relayName;
                if (fourAlias) {
                    assert.equal(target, 100);
                    assert(nickname.equals(Buffer.from('LocalB')));
                    assert(alias && alias.equals(Buffer.from('LocalA\0')));
                    console.log('ALIAS LocalB resolved LocalA');
                }
                socket.write(alias
                    ? Buffer.concat([ints(1327, 0xe0, alias.length), alias, ints(0)])
                    : ints(1327, 0xe0, 0, 1));
                break;
            }
            default:
                reply(1);
        }
    }

    socket.on('data', bytes => {
        try {
            pending = Buffer.concat([pending, bytes]);
            assert(pending.length <= 65536);
            for (;;) {
                const packet = readPacket(pending);
                if (packet === null) break;
                pending = pending.subarray(packet.size);
                handle(packet);
            }
        } catch {
            console.error('Invalid fixture request');
            socket.destroy();
        }
    });
    socket.on('error', () => console.error('Fixture client disconnected'));
    socket.on('close', () => {
        if (hold) console.log('LOGIN released');
        clients.delete(socket);
        roomPlayers.delete(userId);
        if (ownedGameId === 0) return;
        offers.delete(ownedGameId);
        for (const client of clients) client.write(ints(1100, 0x400, ownedGameId));
    });
});

server.on('error', error => {
    console.error(error.code || 'Fixture listen failed');
    process.exit(1);
});
server.listen(port, '127.0.0.1', () => console.log('Listening on 127.0.0.1:' + port));
