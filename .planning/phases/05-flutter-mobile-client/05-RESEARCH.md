# Phase 5: Flutter Mobile Client - Research

**Researched:** 2026-02-24
**Domain:** Flutter mobile app — xterm.dart terminal, WebSocket binary streaming, FCM push notifications, state management, deep-link routing
**Confidence:** HIGH (all primary packages verified via pub.dev official listings; xterm.dart API verified via official API docs)

---

<phase_requirements>
## Phase Requirements

| ID | Description | Research Support |
|----|-------------|-----------------|
| FLUT-01 | App displays session list with real-time status for all sessions | REST `GET /sessions` + WebSocket event stream `/sessions/{id}/events`; Riverpod `StreamProvider` polls events bus; status badges use `SessionEvent` type field |
| FLUT-02 | App provides full interactive terminal view using xterm.dart (input and output) | `xterm: ^4.0.0` — `Terminal.write(String)` for binary PTY output decoded as UTF-8; `Terminal.onOutput` callback sends JSON `{"type":"input","data":"..."}` over WebSocket; `Terminal.onResize` sends `{"type":"resize","cols":N,"rows":N}` |
| FLUT-03 | App receives FCM push notifications when a session needs attention; tapping opens app to that session | `firebase_messaging: ^16.1.1`; notification data payload carries `session_id`; `go_router` deep-links to `/sessions/{id}/terminal`; background handler calls `flutter_local_notifications` for Android foreground display |
| FLUT-04 | App automatically reconnects to a session after a network interruption | `web_socket_channel: ^3.0.3` + exponential-backoff reconnect loop in Riverpod `StreamNotifier`; `connectivity_plus` stream triggers reconnect on transition from `none` to active; gateway WebSocket is stateless — re-connect resumes output |
| FLUT-05 | App can display multiple sessions simultaneously (tab or split view) | Tab-based navigation with `TabBar`/`TabBarView` or `DefaultTabController`; each tab holds its own `Terminal` instance and independent WebSocket connection; Riverpod per-session providers scope state per `sessionId` |
</phase_requirements>

---

## Summary

Phase 5 builds a Flutter mobile app that acts as the sole human-facing client for the ocgw. The backend is fully implemented (Phases 1–4), exposing REST, WebSocket PTY stream, WebSocket event stream, FCM device token registration, and a structured event model. The Flutter app must connect these backend capabilities into a cohesive UI: a session list with live status, a full-screen interactive terminal using `xterm.dart`, deep-linked push notifications via Firebase Cloud Messaging, automatic reconnection after network interruption, and multi-session tabbed display.

The critical integration constraint is that the gateway sends **binary WebSocket frames** for raw PTY output and **text WebSocket frames** for JSON-encoded `SessionEvent` objects on two separate WebSocket connections per session (`/sessions/{id}/stream` for PTY and `/sessions/{id}/events` for events). The Flutter client must distinguish frame types, decode binary frames as UTF-8 strings (since xterm.dart's `Terminal.write(String)` accepts strings, not raw bytes — the gateway's binary frames are UTF-8 byte sequences), and parse text frames as JSON. The `web_socket_channel` package exposes messages as a `Stream<dynamic>` where each message is either `String` (text frame) or `Uint8List` (binary frame) — this is the demultiplexing point.

State management with Riverpod (v3.x) is the standard for complex reactive Flutter apps in 2026. Session list state is driven by polling the `/sessions` REST endpoint (with the event stream triggering refreshes), terminal state is held in per-session `Terminal` instances scoped by `sessionId`, and connection lifecycle (connected/reconnecting/disconnected) is a `StateNotifier`. The app uses `go_router` (v17.x) for declarative routing with deep-link support from FCM notification taps.

**Primary recommendation:** Create the Flutter app at `mobile/` inside the repo. Use `xterm: ^4.0.0` + `web_socket_channel: ^3.0.3` + `flutter_riverpod: ^3.2.1` + `firebase_messaging: ^16.1.1` + `go_router: ^17.1.0`. The WebSocket binary→String decode pattern is the critical integration detail: binary frames must be decoded `utf8.decode(bytes)` before calling `terminal.write(data)`.

---

## Standard Stack

### Core
| Library | Version | Purpose | Why Standard |
|---------|---------|---------|--------------|
| `xterm` | 4.0.0 | Full terminal emulator widget for Flutter | Only maintained Flutter-native terminal emulator; supports mobile (iOS+Android), CJK/emoji, 60fps; `Terminal` class decoupled from `TerminalView` widget; handles all VT100/xterm escape sequences |
| `web_socket_channel` | 3.0.3 | WebSocket client for Dart/Flutter | Official Dart team package (tools.dart.dev); cross-platform; `WebSocketChannel.connect(uri)` + `channel.stream` as `Stream<dynamic>`; messages are `String` (text) or `Uint8List` (binary) — correct for our dual-frame protocol |
| `flutter_riverpod` | 3.2.1 | State management and dependency injection | Flutter Favorite; reactive async patterns (`AsyncNotifier`, `StreamNotifier`); per-session scoped providers with `family` modifier; testable with `ProviderContainer`; v3 uses `@riverpod` code-gen pattern |
| `firebase_messaging` | 16.1.1 | FCM push notification reception | Official FlutterFire package (firebase.google.com); Flutter Favorite; `FirebaseMessaging.onTokenRefresh` triggers token re-registration; supports both background and foreground message handlers; requires `firebase_core: ^4.4.0` |
| `firebase_core` | 4.4.0 | Firebase SDK initialization (required by firebase_messaging) | Required by all FlutterFire plugins; `Firebase.initializeApp()` with platform-specific `google-services.json` / `GoogleService-Info.plist` |
| `go_router` | 17.1.0 | Declarative routing with deep-link support | Official Flutter team package (flutter.dev); Flutter Favorite; `GoRouter` with `extra` parameter passing; `onGenerateRoute` from FCM notification data payloads; `ShellRoute` for persistent bottom nav |
| `flutter_secure_storage` | 10.0.0 | Secure storage for JWT token and gateway URL | Keychain (iOS) + Encrypted SharedPreferences (Android); required to store `human_jwt_secret`-signed JWT persistently without exposing it to the filesystem |

### Supporting
| Library | Version | Purpose | When to Use |
|---------|---------|---------|-------------|
| `connectivity_plus` | 7.0.0 | Network connectivity type stream | Trigger reconnect on transition from `none` → active network type; do NOT use as sole network guard (hotel Wi-Fi can return `wifi` without internet) |
| `flutter_local_notifications` | 18.x | Show notification when app is in foreground (Android) | Android requires explicit foreground notification display via `flutter_local_notifications`; iOS handles foreground display natively |
| `http` | 1.x | REST API calls to gateway | Simple `GET /sessions`, `POST /sessions`, `DELETE /sessions/{id}`, `POST /device-tokens`; authorization header attachment |

### Alternatives Considered
| Instead of | Could Use | Tradeoff |
|------------|-----------|----------|
| `flutter_riverpod` v3 | `bloc` / `flutter_bloc` | bloc is valid and widely used but more boilerplate; Riverpod's `family` modifier is a natural fit for per-session terminal state scoping |
| `web_socket_channel` | `dart:io WebSocket` directly | `dart:io WebSocket` is lower-level and not cross-platform; `web_socket_channel` wraps it with the correct API shape for this use case |
| `go_router` | `Navigator 2.0` directly | go_router is the official Flutter-maintained abstraction over Nav 2.0; deep-link handling is significantly less painful |
| `flutter_secure_storage` | `shared_preferences` | `shared_preferences` stores unencrypted; JWT token must be stored encrypted — never use `shared_preferences` for the auth token |

**Installation (pubspec.yaml):**
```yaml
dependencies:
  flutter:
    sdk: flutter
  xterm: ^4.0.0
  web_socket_channel: ^3.0.3
  flutter_riverpod: ^3.2.1
  riverpod_annotation: ^3.2.1
  firebase_core: ^4.4.0
  firebase_messaging: ^16.1.1
  go_router: ^17.1.0
  flutter_secure_storage: ^10.0.0
  connectivity_plus: ^7.0.0
  http: ^1.2.0
  flutter_local_notifications: ^18.0.0

dev_dependencies:
  build_runner: ^2.4.0
  riverpod_generator: ^3.0.0
  flutter_test:
    sdk: flutter
```

---

## Architecture Patterns

### Recommended Project Structure
```
mobile/
├── lib/
│   ├── main.dart                    # Firebase init, ProviderScope, GoRouter
│   ├── router.dart                  # GoRouter config, deep-link routes
│   ├── models/
│   │   ├── session.dart             # Session data class (id, name, status)
│   │   └── session_event.dart       # SessionEvent JSON deserialization
│   ├── services/
│   │   ├── gateway_client.dart      # HTTP REST client (sessions CRUD, token reg)
│   │   ├── websocket_service.dart   # WebSocket lifecycle + reconnect logic
│   │   └── auth_service.dart        # JWT storage and retrieval
│   ├── providers/
│   │   ├── session_list_provider.dart    # @riverpod AsyncNotifier for session list
│   │   ├── terminal_provider.dart        # @riverpod family — per-sessionId Terminal
│   │   └── connection_provider.dart      # @riverpod StreamNotifier for WS state
│   ├── screens/
│   │   ├── session_list_screen.dart      # FLUT-01: session list with status badges
│   │   ├── terminal_screen.dart          # FLUT-02: full-screen TerminalView
│   │   └── settings_screen.dart         # Gateway URL + JWT token entry
│   └── widgets/
│       ├── session_card.dart             # Status badge, session name, tap handler
│       ├── connection_banner.dart        # Reconnecting indicator overlay
│       └── multi_session_tabs.dart      # FLUT-05: TabBar with per-session state
├── android/
│   └── app/google-services.json         # FCM configuration
├── ios/
│   └── Runner/GoogleService-Info.plist  # FCM configuration
└── pubspec.yaml
```

### Pattern 1: Binary PTY Frame → xterm.dart Write

**What:** The gateway sends raw PTY bytes as WebSocket binary frames. The Flutter client must decode them as UTF-8 strings and feed them to the xterm.dart `Terminal`. Critical: `Terminal.write(String)` takes a `String`, not a `Uint8List`.

**When to use:** Every message from `/sessions/{id}/stream` that is a `Uint8List` (binary frame).

```dart
// Source: https://pub.dev/documentation/xterm/latest/xterm/Terminal/write.html
// Source: https://pub.dev/documentation/web_socket_channel/latest/web_socket_channel/WebSocketChannel-class.html

import 'dart:convert';
import 'dart:typed_data';
import 'package:web_socket_channel/web_socket_channel.dart';
import 'package:xterm/xterm.dart';

class TerminalConnection {
  final Terminal terminal;
  late WebSocketChannel _channel;
  
  void connect(String sessionId, String gatewayUrl, String jwt) {
    final wsUrl = Uri.parse('ws://$gatewayUrl/sessions/$sessionId/stream');
    _channel = WebSocketChannel.connect(
      wsUrl,
      headers: {'Authorization': 'Bearer $jwt'},
    );

    _channel.stream.listen(
      (message) {
        if (message is Uint8List) {
          // Binary frame = raw PTY bytes — decode UTF-8, write to terminal
          terminal.write(utf8.decode(message, allowMalformed: true));
        }
        // text frames on this endpoint are not used (see events endpoint)
      },
      onDone: _onDisconnected,
      onError: (e) => _onDisconnected(),
    );

    // Send initial dimensions on connect (PITFALL: omitting causes garbled display)
    _sendResize(terminal.viewWidth, terminal.viewHeight);
    
    // Hook terminal output (user keystrokes) → WebSocket
    terminal.onOutput = (data) {
      _channel.sink.add(
        jsonEncode({'type': 'input', 'data': data}),
      );
    };

    // Hook terminal resize events → WebSocket
    terminal.onResize = (w, h, pw, ph) {
      _sendResize(w, h);
    };
  }

  void _sendResize(int cols, int rows) {
    _channel.sink.add(
      jsonEncode({'type': 'resize', 'cols': cols, 'rows': rows}),
    );
  }
  
  void _onDisconnected() {
    // Trigger reconnect via Riverpod state update
  }
}
```

### Pattern 2: Exponential Backoff Reconnection (FLUT-04)

**What:** On WebSocket close or error, attempt reconnection with capped exponential backoff. Triggered also by `connectivity_plus` stream when network returns from `none`.

**When to use:** Any session terminal screen while the user has it in view.

```dart
// Source: based on web_socket_channel ^3.0.3 and connectivity_plus ^7.0.0 docs

import 'package:connectivity_plus/connectivity_plus.dart';
import 'dart:async';
import 'dart:math';

class ReconnectingWebSocket {
  static const _maxBackoffMs = 30000;
  static const _baseBackoffMs = 500;
  
  int _attempt = 0;
  Timer? _reconnectTimer;
  StreamSubscription? _connectivitySub;
  
  void startReconnect(void Function() onReconnect) {
    // Cancel any pending timer
    _reconnectTimer?.cancel();
    
    final backoffMs = min(
      _baseBackoffMs * pow(2, _attempt).toInt(),
      _maxBackoffMs,
    );
    _attempt++;
    
    _reconnectTimer = Timer(Duration(milliseconds: backoffMs), onReconnect);
    
    // Also trigger reconnect when connectivity returns from none
    _connectivitySub?.cancel();
    _connectivitySub = Connectivity().onConnectivityChanged.listen((results) {
      if (!results.contains(ConnectivityResult.none)) {
        _reconnectTimer?.cancel();
        onReconnect();
      }
    });
  }
  
  void reset() {
    _attempt = 0;
    _reconnectTimer?.cancel();
    _connectivitySub?.cancel();
  }
}
```

### Pattern 3: FCM Deep-Link to Terminal Screen (FLUT-03)

**What:** Notification data payload from gateway contains `session_id`. When tapped (background/terminated state), `go_router` navigates directly to `/sessions/{session_id}/terminal`.

**When to use:** FCM notification setup in `main.dart` and `router.dart`.

```dart
// Source: firebase_messaging ^16.1.1 docs + go_router ^17.1.0 docs

// In main.dart:
Future<void> _firebaseMessagingBackgroundHandler(RemoteMessage message) async {
  // Background handler must be top-level function (not a closure)
  await Firebase.initializeApp();
  // No navigation here — system will re-launch app via getInitialMessage
}

void main() async {
  WidgetsFlutterBinding.ensureInitialized();
  await Firebase.initializeApp();
  FirebaseMessaging.onBackgroundMessage(_firebaseMessagingBackgroundHandler);
  
  runApp(ProviderScope(child: MyApp()));
}

// In MyApp or router:
// Handle notification tap when app was terminated
final initialMessage = await FirebaseMessaging.instance.getInitialMessage();
final initialExtra = initialMessage?.data['session_id'];

// Handle notification tap when app was in background
FirebaseMessaging.onMessageOpenedApp.listen((message) {
  final sessionId = message.data['session_id'];
  if (sessionId != null) {
    router.go('/sessions/$sessionId/terminal');
  }
});

// GoRouter route:
GoRoute(
  path: '/sessions/:sessionId/terminal',
  builder: (context, state) => TerminalScreen(
    sessionId: state.pathParameters['sessionId']!,
  ),
),
```

### Pattern 4: Riverpod Family for Per-Session Terminal State (FLUT-05)

**What:** Each session gets its own `Terminal` instance and WebSocket connection, scoped by `sessionId` using Riverpod's `family` modifier. This is the correct pattern for FLUT-05 multi-session tabbed display.

**When to use:** Tab bar or split view with independent terminal state per session.

```dart
// Source: flutter_riverpod ^3.2.1 docs (https://riverpod.dev)

import 'package:riverpod_annotation/riverpod_annotation.dart';
import 'package:xterm/xterm.dart';

part 'terminal_provider.g.dart';

// One Terminal instance per session — persists across rebuilds
@riverpod
Terminal terminal(Ref ref, String sessionId) {
  final t = Terminal(maxLines: 10000);
  ref.onDispose(t.dispose); // clean up on provider disposal
  return t;
}

// Connection lifecycle per session
@riverpod
class TerminalConnection extends _$TerminalConnection {
  @override
  ConnectionState build(String sessionId) {
    final terminal = ref.watch(terminalProvider(sessionId));
    // Connect on first build, clean up on dispose
    _connect(sessionId, terminal);
    ref.onDispose(_disconnect);
    return ConnectionState.connecting;
  }
  
  // ...
}
```

### Pattern 5: Session List with Real-Time Status (FLUT-01)

**What:** Session list polling REST `GET /sessions` on a timer, supplemented by the event WebSocket triggering immediate refreshes when a status change arrives.

**When to use:** Session list screen.

```dart
// Initial load + periodic refresh
@riverpod
class SessionList extends _$SessionList {
  @override
  Future<List<Session>> build() async {
    // Subscribe to event bus for any session — refresh on any event
    final eventStream = ref.watch(globalEventStreamProvider);
    eventStream.listen((_) => ref.invalidateSelf());
    
    return ref.watch(gatewayClientProvider).listSessions();
  }
}
```

### Anti-Patterns to Avoid

- **Calling `Terminal.write(Uint8List)` directly:** xterm.dart 4.0.0's `write()` method takes only `String`. Pass raw binary frames through `utf8.decode(bytes, allowMalformed: true)` first. Using `allowMalformed: true` prevents exceptions when a multi-byte sequence is split across two WebSocket frames.
- **Opening a single WebSocket for both PTY and events:** The gateway exposes two separate endpoints. PTY stream (`/sessions/{id}/stream`) and events stream (`/sessions/{id}/events`) are separate WebSocket connections with different message semantics.
- **Creating a new `Terminal` instance on every screen rebuild:** Terminal state (scrollback buffer, cursor position) is lost on recreation. Scope `Terminal` via Riverpod provider that survives widget rebuilds.
- **Not sending initial resize message on connect:** Without the initial `{"type":"resize","cols":N,"rows":N}` message, the tmux pane stays at 80×24 and all TUI apps (opencode, vim) render incorrectly in the Flutter viewport.
- **Using `SharedPreferences` to store the JWT token:** Must use `flutter_secure_storage` — the token authenticates as a human principal with full session control.
- **Blocking UI thread with FCM token registration:** Always do `POST /device-tokens` asynchronously after `FirebaseMessaging.instance.getToken()`. Never call it in `build()`.

---

## Don't Hand-Roll

| Problem | Don't Build | Use Instead | Why |
|---------|-------------|-------------|-----|
| VT100/xterm escape sequence parsing | Custom ANSI parser | `xterm: ^4.0.0` `Terminal` class | ANSI state machine has hundreds of edge cases (color, cursor, alternate screen, bracketed paste, mouse events, CJK widths, emoji); xterm.dart handles all of them |
| FCM token management and push receive | Custom Firebase REST polling | `firebase_messaging: ^16.1.1` | Background message delivery on iOS requires APNs integration that only FlutterFire handles correctly; token refresh lifecycle is complex |
| Deep-link URL parsing and routing | Custom `onGenerateRoute` | `go_router: ^17.1.0` | FCM notification → app launch → navigate requires `getInitialMessage()` handling, `onMessageOpenedApp` stream, URI path mapping — go_router provides all of this |
| Reconnection with backoff | Manual `Timer` chains | `connectivity_plus` + simple backoff logic | `connectivity_plus` provides the exact signal needed (none → active) to trigger reconnect without polling; still need ~5 lines of custom backoff logic since no generic library is needed |
| WebSocket binary/text frame dispatch | Custom byte-stream parser | `web_socket_channel: ^3.0.3` + `Stream.listen` type check | `WebSocketChannel` stream already delivers `Uint8List` for binary and `String` for text — one `is` check in the listener is sufficient |
| Encrypted credential storage | Custom encryption layer | `flutter_secure_storage: ^10.0.0` | iOS Keychain + Android EncryptedSharedPreferences are platform-specific; hand-rolling results in security vulnerabilities or platform-specific crashes |

**Key insight:** The terminal emulation and FCM notification stacks are both complex enough that hand-rolling any part of them produces subtle bugs that only manifest in production (multi-byte sequences, iOS background delivery, token expiry). Use the standard packages unconditionally.

---

## Common Pitfalls

### Pitfall 1: Missing Initial Resize Message — Garbled Terminal on First Connect
**What goes wrong:** The `TerminalView` widget is sized by the Flutter layout engine, but the tmux pane on the server starts at 80×24. All TUI output is rendered at 80 columns in the Flutter terminal view that may be 120+ columns wide, causing wrapped/truncated output and making opencode's UI unusable.
**Why it happens:** Developers implement `terminal.onResize` to send resize messages on user-initiated resizes but forget to send the initial dimensions when the WebSocket connection is first established.
**How to avoid:** In the WebSocket connect function, immediately after the connection is open and ready, send `{"type":"resize","cols":terminal.viewWidth,"rows":terminal.viewHeight}`. The `terminal.viewWidth` and `terminal.viewHeight` are populated after the first frame renders — use `WidgetsBinding.instance.addPostFrameCallback` if connecting before layout completes.
**Warning signs:** `stty size` inside the tmux session returns `24 80` even though the Flutter viewport is larger; TUI applications (opencode prompt, vim) render with incorrect line wrapping.

### Pitfall 2: FCM Token Not Re-Registered on App Reinstall
**What goes wrong:** The FCM token stored in the gateway becomes stale when the user reinstalls the app. The gateway sends FCM notifications to the old token and gets `UNREGISTERED` errors. The user never receives push notifications after reinstall.
**Why it happens:** One-time token registration at app startup is implemented, but `FirebaseMessaging.onTokenRefresh` listener is not set up to push the new token to the gateway.
**How to avoid:** Register two listeners at startup: (1) `FirebaseMessaging.instance.getToken()` for first-run registration, and (2) `FirebaseMessaging.onTokenRefresh.listen(registerTokenWithGateway)` for subsequent refreshes. Always call `POST /device-tokens` with the JWT in the Authorization header so the gateway can associate the token with the human principal.
**Warning signs:** Notifications work after fresh install but stop working after app update or reinstall; no notifications despite sessions reaching `needs_input` state.

### Pitfall 3: WebSocket Reconnect Creates Duplicate Terminal Instances
**What goes wrong:** On reconnect, the `StreamNotifier` or `StatefulWidget` creates a new `Terminal` instance. The old terminal (with scrollback history) is discarded. The user sees a blank screen instead of the existing session output.
**Why it happens:** Terminal state is created inside the widget or connection class instead of in a long-lived Riverpod provider. When the connection drops and reconnects, the owning widget rebuilds and re-creates the terminal.
**How to avoid:** Scope `Terminal` objects in a Riverpod provider keyed by `sessionId` that is NOT invalidated on reconnect. Only the WebSocket connection (the transport layer) should reconnect — the `Terminal` instance (the state layer) must persist across reconnects.
**Warning signs:** Scrollback buffer is empty after reconnect; TUI app state (e.g., vim open file) appears blank even though tmux session is running with content.

### Pitfall 4: Not Handling Foreground FCM Notifications on Android
**What goes wrong:** FCM notifications are delivered and handled in the background, but when the app is in the foreground on Android, no notification appears in the notification bar. iOS shows foreground notifications natively via `presentAlert: true`.
**Why it happens:** Android suppresses FCM notifications when the app is in the foreground by default — `FirebaseMessaging.onMessage` fires but nothing is shown to the user.
**How to avoid:** Add `flutter_local_notifications` and in `FirebaseMessaging.onMessage.listen`, display a local notification that deep-links to the session using the same routing logic as background notifications. The FCM message data payload `session_id` drives the navigation.
**Warning signs:** Tapping a session in the background opens the terminal, but while in the app no notification appears for new `needs_input` events.

### Pitfall 5: TerminalView Keyboard Input on Mobile
**What goes wrong:** On iOS/Android, the software keyboard may not appear when tapping the `TerminalView`, or special keys (arrow keys, Ctrl+C, Escape) don't work correctly.
**Why it happens:** `TerminalView` uses Flutter's focus system and `TextInputClient` for mobile keyboard integration. Without `autofocus: true` on the `TerminalView` and proper `FocusNode` management in multi-tab layouts, focus is lost when switching tabs.
**How to avoid:** Set `autofocus: true` on the `TerminalView`. In multi-session tab layouts, explicitly `requestFocus()` the terminal's `FocusNode` when a tab becomes active (`TabController.addListener` or `onPageChanged`). The `TerminalView` accepts a `FocusNode` parameter for this purpose.
**Warning signs:** Tapping the terminal doesn't open the keyboard; Ctrl+C / Ctrl+Z don't work; switching between session tabs requires tapping the terminal to restore keyboard.

---

## Code Examples

Verified patterns from official sources:

### xterm.dart Terminal + Remote WebSocket (Adapted from Official Example)
```dart
// Source: https://github.com/TerminalStudio/xterm.dart/blob/master/example/lib/main.dart
// Adapted: flutter_pty replaced with web_socket_channel for remote terminal

import 'dart:convert';
import 'dart:typed_data';
import 'package:flutter/material.dart';
import 'package:web_socket_channel/web_socket_channel.dart';
import 'package:xterm/xterm.dart';

class RemoteTerminalWidget extends StatefulWidget {
  const RemoteTerminalWidget({
    required this.sessionId,
    required this.gatewayUrl,
    required this.jwt,
    super.key,
  });
  final String sessionId, gatewayUrl, jwt;

  @override
  State<RemoteTerminalWidget> createState() => _RemoteTerminalWidgetState();
}

class _RemoteTerminalWidgetState extends State<RemoteTerminalWidget> {
  final terminal = Terminal(maxLines: 10000);
  final terminalController = TerminalController();
  late WebSocketChannel _channel;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _connect());
  }

  void _connect() {
    final uri = Uri.parse(
      'ws://${widget.gatewayUrl}/sessions/${widget.sessionId}/stream',
    );
    _channel = WebSocketChannel.connect(uri);

    _channel.stream.listen(
      (msg) {
        if (msg is Uint8List) {
          // Binary frame: raw PTY bytes — decode and feed to terminal emulator
          terminal.write(utf8.decode(msg, allowMalformed: true));
        }
        // Text frames on stream endpoint: not used (events come on /events WS)
      },
      onDone: () { /* trigger reconnect */ },
    );

    // Send initial terminal size to synchronize tmux pane dimensions
    _channel.sink.add(jsonEncode({
      'type': 'resize',
      'cols': terminal.viewWidth,
      'rows': terminal.viewHeight,
    }));

    // Route terminal output (keystrokes) to gateway
    terminal.onOutput = (data) {
      _channel.sink.add(jsonEncode({'type': 'input', 'data': data}));
    };

    // Route terminal resize events to gateway
    terminal.onResize = (w, h, _, __) {
      _channel.sink.add(jsonEncode({'type': 'resize', 'cols': w, 'rows': h}));
    };
  }

  @override
  void dispose() {
    _channel.sink.close();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      backgroundColor: Colors.black,
      body: SafeArea(
        child: TerminalView(
          terminal,
          controller: terminalController,
          autofocus: true,
        ),
      ),
    );
  }
}
```

### Event Stream → Session Status Badges
```dart
// Source: web_socket_channel ^3.0.3 + flutter_riverpod ^3.2.1 patterns

import 'dart:convert';
import 'package:riverpod_annotation/riverpod_annotation.dart';
import 'package:web_socket_channel/web_socket_channel.dart';

part 'event_stream_provider.g.dart';

@riverpod
Stream<SessionEvent> sessionEvents(Ref ref, String sessionId) async* {
  final jwt = await ref.watch(authServiceProvider).getToken();
  final uri = Uri.parse(
    'ws://${ref.watch(gatewayUrlProvider)}/sessions/$sessionId/events',
  );
  final channel = WebSocketChannel.connect(uri);
  
  ref.onDispose(() => channel.sink.close());
  
  await for (final msg in channel.stream) {
    if (msg is String) {
      yield SessionEvent.fromJson(jsonDecode(msg));
    }
  }
}
```

### FCM Token Registration with Gateway
```dart
// Source: firebase_messaging ^16.1.1 official docs

Future<void> registerFcmToken(GatewayClient client) async {
  final token = await FirebaseMessaging.instance.getToken();
  if (token != null) {
    await client.registerDeviceToken(token);
  }
  
  // Re-register when token is refreshed (app reinstall, FCM rotation)
  FirebaseMessaging.onTokenRefresh.listen((newToken) {
    client.registerDeviceToken(newToken);
  });
}
```

### Go Router with FCM Deep-Link
```dart
// Source: go_router ^17.1.0 docs + firebase_messaging docs

final router = GoRouter(
  initialLocation: '/sessions',
  routes: [
    GoRoute(path: '/sessions', builder: (_, __) => const SessionListScreen()),
    GoRoute(
      path: '/sessions/:sessionId/terminal',
      builder: (context, state) => TerminalScreen(
        sessionId: state.pathParameters['sessionId']!,
      ),
    ),
  ],
);

// In main() — handle cold-start notification tap
final initialMessage = await FirebaseMessaging.instance.getInitialMessage();
if (initialMessage?.data['session_id'] != null) {
  router.go('/sessions/${initialMessage!.data['session_id']}/terminal');
}

// Background notification tap
FirebaseMessaging.onMessageOpenedApp.listen((msg) {
  final sid = msg.data['session_id'];
  if (sid != null) router.go('/sessions/$sid/terminal');
});
```

---

## State of the Art

| Old Approach | Current Approach | When Changed | Impact |
|--------------|------------------|--------------|--------|
| `Provider` package for state | `flutter_riverpod` v3.x with code-gen | 2022–2024 | Better async support, `family` for scoped state, compile-time provider access |
| `Navigator 1.0` + manual deep-link | `go_router` v17 | 2022+ | Declarative routes, FCM deep-link handling built-in |
| `gorilla/websocket` on server side | `coder/websocket` (already implemented) | Phase 1 decision | No client-side impact — gateway already uses `coder/websocket` |
| FCM Legacy HTTP API (server-key) | FCM HTTP v1 API via `firebase-admin-go` (already implemented) | 2023 | Server already sends v1 — Flutter client receives via `firebase_messaging` regardless |
| Polling REST for session status | Event WebSocket (`/sessions/{id}/events`) + polling | Already implemented in Phase 4 | Flutter can react to `SessionEvent` in near-real-time without polling |

**Deprecated/outdated:**
- `xterm` versions < 3.0: Older API without mobile keyboard support — use `^4.0.0`.
- `firebase_messaging` v14 and below: Different handler API; v16+ is the current API with `onMessage`, `onMessageOpenedApp`, `onBackgroundMessage`.

---

## Open Questions

1. **iOS vs Android targeting**
   - What we know: STATE.md notes "Flutter target platforms (iOS, Android, or both) — unresolved before Phase 5". The gateway's FCM config with `firebase-admin-go` sends data-only messages, not notification messages — this affects iOS behavior.
   - What's unclear: iOS requires APNs entitlements in the Xcode project (provisioning profile, capabilities). Android-only is simpler for the initial build.
   - Recommendation: Build for Android first (simpler FCM setup — `google-services.json` only, no Xcode entitlements). Add iOS after Android is validated. The `firebase_messaging` package supports both, but iOS requires: (a) APNs auth key in Firebase console, (b) `GoogleService-Info.plist`, (c) background modes capability in Xcode, (d) `aps-environment` entitlement.

2. **No scrollback replay on reconnect**
   - What we know: REQUIREMENTS.md lists scrollback replay (`TERM-v2-01`) as a v2 feature. After network reconnect, the Flutter terminal shows a blank view until new PTY output arrives.
   - What's unclear: How disruptive is this UX gap? (likely acceptable for v1 — tmux session is running, output resumes).
   - Recommendation: Accept blank-on-reconnect for v1. Add a visible "Reconnected — output continues" status message via `terminal.write()` to inform the user that the session is live.

3. **JWT token generation and delivery**
   - What we know: The gateway validates a human JWT (HS256, secret from config). The Flutter app needs this token to authenticate.
   - What's unclear: No mechanism is defined for how the human user gets a JWT into the Flutter app. Presumably manually configured (paste into settings screen).
   - Recommendation: Implement a settings screen where the user enters the gateway's Tailscale IP, port, and a pre-generated JWT. Store in `flutter_secure_storage`. This is the minimal v1 auth UX — no OAuth flow needed for a single-user system.

---

## Sources

### Primary (HIGH confidence)
- `xterm: ^4.0.0` — pub.dev: https://pub.dev/packages/xterm — API docs: https://pub.dev/documentation/xterm/latest/xterm/Terminal-class.html — version, write(String) signature, onOutput/onResize callbacks, viewWidth/viewHeight properties verified
- `web_socket_channel: ^3.0.3` — pub.dev: https://pub.dev/packages/web_socket_channel — cross-platform WebSocketChannel API, Stream<dynamic> message types (String/Uint8List) verified
- `flutter_riverpod: ^3.2.1` — pub.dev: https://pub.dev/packages/flutter_riverpod — version, family modifier, AsyncNotifier pattern verified
- `firebase_messaging: ^16.1.1` — pub.dev: https://pub.dev/packages/firebase_messaging — version, onTokenRefresh, onBackgroundMessage, onMessageOpenedApp verified
- `firebase_core: ^4.4.0` — pub.dev: https://pub.dev/packages/firebase_core — version, dependency requirement verified
- `go_router: ^17.1.0` — pub.dev: https://pub.dev/packages/go_router — version, ShellRoute, deep-link API, pathParameters verified
- `flutter_secure_storage: ^10.0.0` — pub.dev: https://pub.dev/packages/flutter_secure_storage — version, iOS Keychain + Android EncryptedSharedPreferences confirmed
- `connectivity_plus: ^7.0.0` — pub.dev: https://pub.dev/packages/connectivity_plus — version, onConnectivityChanged stream, ConnectivityResult.none verified
- xterm.dart example: https://raw.githubusercontent.com/TerminalStudio/xterm.dart/master/example/lib/main.dart — official usage pattern verified

### Secondary (MEDIUM confidence)
- xterm.dart `write(String)` method signature — https://pub.dev/documentation/xterm/latest/xterm/Terminal/write.html — confirms String-only input; binary Uint8List must be decoded before passing
- Gateway API routes confirmed from actual source code: `/sessions/{id}/stream` (binary WS), `/sessions/{id}/events` (text JSON WS), `/device-tokens` (POST), per `cmd/gateway/main.go` and `internal/handler/`
- SessionEvent JSON structure confirmed from `internal/events/types.go`: `{"event":"session_needs_input","session_id":"...","timestamp":"...","current_status":"needs_input"}`

### Tertiary (LOW confidence)
- `flutter_local_notifications` version ^18.x — not independently verified against pub.dev (listed as ^18.0.0 based on training data — verify current version before implementing)
- iOS FCM APNs background modes configuration — iOS entitlement requirements based on FlutterFire documentation patterns; exact Xcode steps require verification against current Firebase docs at https://firebase.google.com/docs/flutter/setup?platform=ios

---

## Metadata

**Confidence breakdown:**
- Standard stack: HIGH — all primary packages verified via pub.dev official listings with version numbers
- Architecture: HIGH — backend API surface confirmed from actual source code (cmd/gateway/main.go, internal/handler/deps.go, internal/events/types.go); Flutter patterns derived from verified library APIs
- Pitfalls: HIGH — pitfalls 1/3/5 are mechanistically derived from the verified API behavior (xterm write(String), Terminal instance lifecycle, TerminalView focus); pitfalls 2/4 are verified from firebase_messaging docs

**Research date:** 2026-02-24
**Valid until:** 2026-03-24 (pub.dev packages update frequently; re-verify flutter_local_notifications version before implementing)
