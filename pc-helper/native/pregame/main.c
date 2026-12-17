/*
 * DirectPlay 3A endpoint used by the BnG-Pilot Windows client.
 * Session semantics follow the project's Android net/pregame-peer.c.
 * Only our own IPC is implemented here. DirectPlay and the user's local
 * Worm2NAT provider handle discovery, authentication and reliable delivery.
 */
#define _WIN32_WINNT 0x0602
#define COBJMACROS
#include <windows.h>
#include <initguid.h>
#include <dplay.h>
#include <dplobby.h>
#include <stdint.h>
#include <stdio.h>
#include <string.h>

static const GUID application = {0xf6ae4681, 0xacf0, 0x11d1,
                                 {0xbb, 0x5e, 0, 0xa0, 0xc9, 0x44, 0x6c, 0x45}};
// Separate DirectPlay discovery for the opt-in two-teams-per-player protocol.
// Keep this in sync with multiTeamApp in dptransport/setup.go.
static const GUID multi_team_v1 = {0x3498efe8, 0x6cd6, 0x4fa2,
                                   {0xaa, 0x20, 0x92, 0x35, 0xbb, 0x35, 0xff, 0xdf}};
enum { OPENED = 1, MESSAGE, SENT, FAILURE, NAMED_MESSAGE, GROUP_CLOSED };
enum { SESSION_PUBLIC = 2, SESSION_PROTECTED = 3 };
enum { HOSTING = 1, MULTI_TEAM = 2, TEAM_EDIT = 4, TRIO = 8,
       FOUR = 16, FIVE = 32, SIX = 64, NAME_BYTES = 17 };
// Fixed capacities have distinct discovery GUIDs. Never negotiate a lower
// player count or use this table for the original game's own session.
typedef struct {
    BYTE flag;
    DWORD seats;
    GUID app;
} Group;
static const Group groups[] = {
    {TRIO, 3, {0x170c5769, 0x18a7, 0x4f80, {0x8a, 0x06, 0x5b, 0x14, 0xc0, 0x36, 0xe3, 0xad}}},
    {FOUR, 4, {0x397e3cd8, 0xa72e, 0x4995, {0xbb, 0x5d, 0x6c, 0xc2, 0x6c, 0x86, 0xed, 0x18}}},
    {FIVE, 5, {0x581d0df7, 0xf78c, 0x4538, {0x90, 0x25, 0x7c, 0xdf, 0x61, 0x4c, 0x41, 0xab}}},
    {SIX, 6, {0xbb0df8b4, 0x6e95, 0x4f50, {0x8f, 0x9c, 0xbf, 0xa9, 0xfb, 0xb4, 0xd5, 0x9a}}},
};

static const Group *group_mode(BYTE flags) {
    for (size_t i = 0; i < ARRAYSIZE(groups); i++) {
        if ((flags & ~HOSTING) == groups[i].flag) return &groups[i];
    }
    return NULL;
}
// Application-defined DPSESSIONDESC2 fields. On x86 the eight bytes read
// "BNGEDIT" followed by a version byte. Unknown versions stay in classic mode.
enum {
    TEAM_EDIT_VERSION = 1,
    EDIT_MAGIC = 0x45474E42,
    EDIT_PROTOCOL = 0x00544944 | (TEAM_EDIT_VERSION << 24)
};
typedef struct {
    BYTE flags;
    char nick[17], host[17], password[17];
} Config;
_Static_assert(sizeof(Config) == 52 && sizeof(void *) == 4, "Requires x86 IPC layout");
static HANDLE input, output;

static BOOL valid_config(const Config *config) {
    return (!(config->flags & ~(HOSTING | MULTI_TEAM | TEAM_EDIT)) || group_mode(config->flags)) &&
           config->nick[0] &&
           ((config->flags & HOSTING) || config->host[0]) &&
           !config->nick[16] && !config->host[16] && !config->password[16];
}

static DPSESSIONDESC2 description(const Config *config) {
    DPSESSIONDESC2 session = {.dwSize = sizeof(session)};
    const Group *group = group_mode(config->flags);
    session.guidApplication = group ? group->app :
                              config->flags & MULTI_TEAM ? multi_team_v1 : application;
    if (config->flags & HOSTING) {
        session.dwMaxPlayers = group ? group->seats : 24;
    }
    if ((config->flags & (HOSTING | TEAM_EDIT)) == (HOSTING | TEAM_EDIT)) {
        session.dwUser3 = EDIT_MAGIC;
        session.dwUser4 = EDIT_PROTOCOL;
    }
    return session;
}

static BOOL read_exact(void *buffer, DWORD size) {
    BYTE *next = buffer;
    while (size) {
        DWORD n;
        if (!ReadFile(input, next, size, &n, NULL) || !n) return FALSE;
        next += n;
        size -= n;
    }
    return TRUE;
}

static BOOL emit(DWORD type, DWORD id, const void *data, DWORD length) {
    DWORD header[] = {type, id, length}, n;
    if (!WriteFile(output, header, sizeof(header), &n, NULL) || n != sizeof(header)) return FALSE;
    return !length || (WriteFile(output, data, length, &n, NULL) && n == length);
}

typedef struct {
    DPSESSIONDESC2 session;
    BOOL found, protection_changed;
    BOOL allow_edit, team_edit;
} Selection;

static BOOL protected_session(LPCDPSESSIONDESC2 session) {
    return (session->dwFlags & DPSESSION_PASSWORDREQUIRED) ||
           ((session->dwUser1 & 0xff) == SESSION_PROTECTED);
}

// Before creating our local player at least one seat must remain. New modes
// also require a real session instance, an existing host on the guest side
// and no automatic promotion of a guest.
static BOOL matches_group(const Group *group, LPCDPSESSIONDESC2 session, BOOL hosting) {
    static const GUID empty = {0};
    return session->dwSize == sizeof(*session) &&
           IsEqualGUID(&session->guidApplication, &group->app) &&
           session->dwMaxPlayers == group->seats && session->dwCurrentPlayers < group->seats &&
           (group->flag == TRIO || (!(session->dwFlags & DPSESSION_MIGRATEHOST) &&
             (hosting || session->dwCurrentPlayers) && !IsEqualGUID(&session->guidInstance, &empty)));
}

static BOOL CALLBACK choose(LPCDPSESSIONDESC2 session, DWORD *timeout, DWORD flags, void *context) {
    (void)timeout;
    Selection *choice = context;
    if (!session || (flags & DPESC_TIMEDOUT) ||
        !IsEqualGUID(&session->guidApplication, &choice->session.guidApplication)) return TRUE;
    for (size_t i = 0; i < ARRAYSIZE(groups); i++) {
        if (IsEqualGUID(&choice->session.guidApplication, &groups[i].app) &&
            !matches_group(&groups[i], session, FALSE)) return TRUE;
    }
    choice->protection_changed = protected_session(session) != (choice->session.lpszPasswordA != NULL);
    choice->team_edit = choice->allow_edit && !choice->protection_changed &&
                        session->dwSize == sizeof(*session) &&
                        session->dwUser3 == EDIT_MAGIC && session->dwUser4 == EDIT_PROTOCOL;
    choice->session.guidInstance = session->guidInstance;
    choice->found = TRUE;
    return FALSE;
}

// Enumeration and Open are separate operations. For the new group modes
// verify the actual joined session before creating the local player.
static HRESULT verify_open(LPDIRECTPLAY3A dp, const Group *group, BOOL hosting,
                           const GUID *instance, BOOL locked) {
    if (!group || group->flag == TRIO) return S_OK;
    union { DPSESSIONDESC2 desc; BYTE data[1024]; } buffer = {0};
    DWORD size = sizeof(buffer);
    HRESULT hr = IDirectPlay3_GetSessionDesc(dp, &buffer, &size);
    if (SUCCEEDED(hr)) {
        if (size < sizeof(buffer.desc) || size > sizeof(buffer) ||
            !matches_group(group, &buffer.desc, hosting) ||
            (!hosting && !IsEqualGUID(&buffer.desc.guidInstance, instance))) {
            hr = DPERR_NOSESSIONS;
        } else if (protected_session(&buffer.desc) != locked) {
            hr = DPERR_ACCESSDENIED;
        }
    }
    SecureZeroMemory(&buffer, sizeof(buffer));
    return hr;
}

static HRESULT open_session(LPDIRECTPLAY3A dp, Config *config, BOOL *team_edit) {
    DPSESSIONDESC2 session = description(config);
    const Group *group = group_mode(config->flags);
    char *secret = config->password[0] ? config->password : NULL;
    if (config->flags & HOSTING) {
        session.dwFlags = DPSESSION_KEEPALIVE;
        if (!group) session.dwFlags |= DPSESSION_MIGRATEHOST;
        session.lpszSessionNameA = config->nick;
        session.lpszPasswordA = secret;
        session.dwUser1 = secret ? SESSION_PROTECTED : SESSION_PUBLIC;
        if (secret) session.dwFlags |= DPSESSION_PASSWORDREQUIRED;
        HRESULT hr = IDirectPlay3_Open(dp, &session, DPOPEN_CREATE);
        if (SUCCEEDED(hr)) {
            hr = verify_open(dp, group, TRUE, NULL, secret != NULL);
            if (FAILED(hr)) IDirectPlay3_Close(dp);
        }
        if (SUCCEEDED(hr)) *team_edit = !!(config->flags & TEAM_EDIT);
        return hr;
    }
    Selection choice = {.session = session, .allow_edit = !!(config->flags & TEAM_EDIT)};
    choice.session.lpszPasswordA = secret;
    DWORD started = GetTickCount();
    while (!choice.found && GetTickCount() - started < 12000) {
        HRESULT hr = IDirectPlay3_EnumSessions(dp, &session, 800, choose, &choice,
                          DPENUMSESSIONS_AVAILABLE | DPENUMSESSIONS_PASSWORDREQUIRED);
        if (FAILED(hr)) return hr;
        if (!choice.found) Sleep(150);
    }
    if (!choice.found) return DPERR_NOSESSIONS;
    if (choice.protection_changed) return DPERR_ACCESSDENIED;
    const GUID expected = choice.session.guidInstance;
    HRESULT hr = IDirectPlay3_Open(dp, &choice.session, DPOPEN_JOIN);
    if (SUCCEEDED(hr)) {
        hr = verify_open(dp, group, FALSE, &expected, secret != NULL);
        if (FAILED(hr)) IDirectPlay3_Close(dp);
    }
    if (SUCCEEDED(hr)) *team_edit = choice.team_edit;
    return hr;
}

static HRESULT create_client(Config *config, LPDIRECTPLAY3A *dp) {
    GUID tcp = DPSPGUID_TCPIP;
    if (config->flags & HOSTING) {
        LPDIRECTPLAY base = NULL;
        HRESULT hr = DirectPlayCreate(&tcp, &base, NULL);
        if (FAILED(hr)) return hr;
        hr = IDirectPlay_QueryInterface(base, &IID_IDirectPlay3A, (void **)dp);
        IDirectPlay_Release(base);
        return hr;
    }
    HRESULT hr = CoCreateInstance(&CLSID_DirectPlay, NULL, CLSCTX_INPROC_SERVER,
                                  &IID_IDirectPlay3A, (void **)dp);
    if (FAILED(hr)) return hr;
    LPDIRECTPLAYLOBBYA lobby = NULL;
    hr = DirectPlayLobbyCreateA(NULL, &lobby, NULL, NULL, 0);
    if (FAILED(hr)) return hr;
    BYTE address[512];
    DWORD size = sizeof(address);
    hr = IDirectPlayLobby_CreateAddress(lobby, &tcp, &DPAID_INet, config->host,
                                       (DWORD)strlen(config->host), address, &size);
    IDirectPlayLobby_Release(lobby);
    if (FAILED(hr)) return hr;
    return IDirectPlay3_InitializeConnection(*dp, address, 0);
}

// Only the short ANSI name of the actual sender is relevant. Return no
// pointers, long names or provider padding across the IPC boundary.
static BOOL copy_short_name(const DPNAME *name, DWORD size, BYTE out[NAME_BYTES]) {
    if (size < sizeof(*name) || name->dwSize != sizeof(*name)) return FALSE;
    uintptr_t base = (uintptr_t)name, text = (uintptr_t)name->lpszShortNameA;
    if (text < base + sizeof(*name) || text - base >= size) return FALSE;
    size_t available = size - (text - base);
    if (available > NAME_BYTES) available = NAME_BYTES;
    const char *end = memchr(name->lpszShortNameA, 0, available);
    if (!end || end == name->lpszShortNameA) return FALSE;
    memset(out, 0, NAME_BYTES);
    memcpy(out, name->lpszShortNameA, (size_t)(end - name->lpszShortNameA));
    return TRUE;
}

static HRESULT sender_name(LPDIRECTPLAY3A dp, DPID from, BYTE out[NAME_BYTES]) {
    union { DPNAME name; BYTE bytes[512]; } record = {0};
    DWORD size = sizeof(record);
    HRESULT hr = IDirectPlay3_GetPlayerName(dp, from, &record, &size);
    if (FAILED(hr)) return hr;
    if (size > sizeof(record) || !copy_short_name(&record.name, size, out)) return DPERR_INVALIDPLAYER;
    return S_OK;
}

static HRESULT transfer(LPDIRECTPLAY3A dp, DPID player, const Group *group) {
    enum { CAPACITY = 65536 };
    static BYTE packet[NAME_BYTES + CAPACITY];
    BYTE *data = packet + NAME_BYTES;
    // In fixed groups an IPC failure cannot stand in for a clean shutdown.
    // EOF is valid only between complete commands. Preserve old modes.
    const HRESULT pipe_error = group && group->seats >= 4 ? E_FAIL : S_OK;
    for (;;) {
        DWORD available;
        if (!PeekNamedPipe(input, NULL, 0, NULL, &available, NULL))
            return GetLastError() == ERROR_BROKEN_PIPE ? S_OK : pipe_error;
        if (available) {
            DWORD command[2];
            if (!read_exact(command, sizeof(command))) return pipe_error;
            DWORD n = command[1];
            if (!n || n > CAPACITY) return E_INVALIDARG;
            if (!read_exact(data, n)) return pipe_error;
            HRESULT hr = IDirectPlay3_Send(dp, player, command[0], DPSEND_GUARANTEED, data, n);
            if (FAILED(hr)) return hr;
            if (!emit(SENT, command[0], NULL, 0)) return pipe_error;
        }
        DPID from = 0, to = 0;
        DWORD n = CAPACITY;
        HRESULT hr = IDirectPlay3_Receive(dp, &from, &to, DPRECEIVE_ALL, data, &n);
        if (hr == DPERR_NOMESSAGES) { Sleep(5); continue; }
        if (FAILED(hr)) return hr;
        if (from == DPID_SYSMSG) {
            // Never export DirectPlay pointers, session metadata or player secrets.
            if (n < sizeof(DWORD)) continue;
            DWORD kind;
            memcpy(&kind, data, sizeof(kind));
            if (kind == DPSYS_CREATEPLAYERORGROUP || kind == DPSYS_DESTROYPLAYERORGROUP) {
                if (n < 12) continue;
                n = 12;
            } else if (kind == DPSYS_SESSIONLOST || kind == DPSYS_HOST) {
                n = 4;
            } else continue;
        }
        if (group && from != DPID_SYSMSG && n) {
            if (from == DPID_UNKNOWN || from == player) return DPERR_INVALIDPLAYER;
            // Discard unresolvable senders, including stale packets after
            // DESTROY. Never recover a nickname from application payloads.
            hr = sender_name(dp, from, packet);
            if (FAILED(hr)) return hr;
            if (!emit(NAMED_MESSAGE, from, packet, NAME_BYTES + n)) return pipe_error;
        } else if (n && !emit(MESSAGE, from, data, n)) return pipe_error;
    }
}

int main(void) {
    SetErrorMode(SEM_FAILCRITICALERRORS | SEM_NOGPFAULTERRORBOX | SEM_NOOPENFILEERRORBOX);
    SetDefaultDllDirectories(LOAD_LIBRARY_SEARCH_APPLICATION_DIR | LOAD_LIBRARY_SEARCH_SYSTEM32);
    input = GetStdHandle(STD_INPUT_HANDLE);
    // The provider reports asynchronous relay registration on stdout.
    // Keep binary IPC on a private copy of stderr and flush status promptly.
    HANDLE self = GetCurrentProcess();
    if (!DuplicateHandle(self, GetStdHandle(STD_ERROR_HANDLE), self, &output,
                         0, FALSE, DUPLICATE_SAME_ACCESS) || !freopen("NUL", "w", stderr)) return 2;
    setvbuf(stdout, NULL, _IONBF, 0);
    Config config;
    if (!read_exact(&config, sizeof(config)) || !valid_config(&config)) return 2;
    HRESULT hr = CoInitialize(NULL);
    BOOL initialized = SUCCEEDED(hr), opened = FALSE, team_edit = FALSE;
    LPDIRECTPLAY3A dp = NULL;
    if (initialized) hr = create_client(&config, &dp);
    if (SUCCEEDED(hr)) {
        hr = open_session(dp, &config, &team_edit);
        opened = SUCCEEDED(hr);
    }
    if (!(config.flags & HOSTING)) SecureZeroMemory(config.password, sizeof(config.password));
    const Group *group = group_mode(config.flags);
    DPID player = 0;
    HRESULT shutdown_result[2] = {E_FAIL, E_FAIL};
    BOOL report_shutdown = FALSE;
    if (opened) {
        DPNAME name = {.dwSize = sizeof(name)};
        name.lpszShortNameA = config.nick;
        hr = IDirectPlay3_CreatePlayer(dp, &player, &name, NULL, NULL, 0, 0);
        // No descriptor, password or untrusted remote bits enter the pipe.
        // Keep classic OPENED frames unchanged. A group always confirms its
        // separate discovery mode; an older helper cannot silently downgrade.
        const BYTE feature = group ? group->flag : team_edit ? TEAM_EDIT : 0;
        if (SUCCEEDED(hr) && emit(OPENED, player, &feature, feature ? 1 : 0)) {
            hr = transfer(dp, player, group);
            report_shutdown = SUCCEEDED(hr) && group && group->seats >= 4;
            shutdown_result[0] = IDirectPlay3_DestroyPlayer(dp, player);
            // The other providers can reply to the departure. Give the
            // receive thread time to drain these before Close tears down
            // the socket. This is not a remote acknowledgement.
            if (report_shutdown && SUCCEEDED(shutdown_result[0])) Sleep(80);
        }
    }
    if (FAILED(hr)) emit(FAILURE, (DWORD)hr, NULL, 0);
    if (opened) shutdown_result[1] = IDirectPlay3_Close(dp);
    if (dp) IDirectPlay3_Release(dp);
    if (initialized) CoUninitialize();
    SecureZeroMemory(&config, sizeof(config));
    if (report_shutdown &&
        (!emit(GROUP_CLOSED, player, shutdown_result, sizeof(shutdown_result)) ||
         FAILED(shutdown_result[0]) || FAILED(shutdown_result[1]))) return 1;
    return FAILED(hr) ? 1 : 0;
}
