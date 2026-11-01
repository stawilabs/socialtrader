import 'dart:async';

import 'package:flutter/widgets.dart';
import 'package:reown_appkit/reown_appkit.dart';
import 'package:socialtrader/core/wallet/wallet_backend.dart';

/// Mobile/desktop signing through WalletConnect v2 (Reown AppKit).
///
/// The AppKit modal needs a [BuildContext] to render its wallet picker, so the modal is created
/// lazily on the first [connect] from [contextResolver] (the app's navigator). Every JSON-RPC
/// request is relayed to the paired wallet, which the modal foregrounds on mobile.
class WalletConnectBackend implements WalletBackend {
  WalletConnectBackend({
    required this.projectId,
    required this.contextResolver,
    this.appUrl = 'https://stawi.org',
    this.initTimeout = const Duration(seconds: 20),
    @visibleForTesting Future<IReownAppKitModal> Function()? createModal,
  }) : assert(projectId.isNotEmpty, 'WalletConnectBackend needs a project id'),
       _createModalOverride = createModal;

  /// Reown cloud project id (from `--dart-define=WALLETCONNECT_PROJECT_ID`).
  final String projectId;
  final BuildContext? Function() contextResolver;
  final String appUrl;

  /// How long the first connect waits for AppKit to reach the Reown relay. With a wrong project id
  /// or no network the SDK retries forever, so without this bound the UI spins indefinitely.
  final Duration initTimeout;
  final Future<IReownAppKitModal> Function()? _createModalOverride;

  /// Deep link wallets use to return to this app after signing. Registered in the Android
  /// manifest (and `CFBundleURLTypes` on iOS) as `org.stawi.socialtrader`.
  static const redirectScheme = 'org.stawi.socialtrader';
  static const redirectUri = '$redirectScheme://wc';
  static const _namespace = 'eip155';

  /// Chains the terminal can trade on. Registered with AppKit so the wallet picker and
  /// chain-switch requests know their RPC endpoints.
  static const networks = <ReownAppKitModalNetworkInfo>[
    ReownAppKitModalNetworkInfo(
      name: 'Sonic',
      chainId: '146',
      currency: 'S',
      rpcUrl: 'https://rpc.soniclabs.com',
      explorerUrl: 'https://sonicscan.org',
    ),
    ReownAppKitModalNetworkInfo(
      name: 'Sonic Testnet',
      chainId: '14601',
      currency: 'S',
      rpcUrl: 'https://rpc.testnet.soniclabs.com',
      explorerUrl: 'https://testnet.sonicscan.org',
      isTestNetwork: true,
    ),
  ];

  static ReownAppKitModalNetworkInfo? networkFor(int chainId) =>
      networks.where((n) => n.chainId == '$chainId').firstOrNull;

  static String caip2(int chainId) => '$_namespace:$chainId';

  IReownAppKitModal? _modal;
  Future<IReownAppKitModal>? _initializing;
  int _attempt = 0;
  final StreamController<WalletAccount?> _changes = StreamController<WalletAccount?>.broadcast();

  @override
  WalletBackendKind get kind => WalletBackendKind.walletConnect;

  @override
  bool get canSign => true;

  @override
  Stream<WalletAccount?> get changes => _changes.stream;

  Future<IReownAppKitModal> _ensureModal() {
    final existing = _modal;
    if (existing != null) return Future.value(existing);
    final inflight = _initializing;
    if (inflight != null) return inflight;

    // Each attempt carries a token. `Future.timeout` abandons the future but cannot cancel the
    // SDK call behind it, so an attempt that finishes after the deadline must not attach itself:
    // the token no longer matches and the straggler is disposed instead.
    final attempt = ++_attempt;
    final create = _createModalOverride ?? _createModal;
    final future = create().then((modal) {
      if (attempt != _attempt || _modal != null) {
        unawaited(modal.dispose());
        throw StateError('WalletConnect initialisation was superseded.');
      }
      _attach(modal);
      return modal;
    });
    return _initializing = future
        .timeout(
          initTimeout,
          onTimeout: () {
            _attempt++;
            throw StateError(
              'WalletConnect could not reach the Reown relay within ${initTimeout.inSeconds}s. '
              'Check WALLETCONNECT_PROJECT_ID and the network connection.',
            );
          },
        )
        .whenComplete(() => _initializing = null);
  }

  void _attach(IReownAppKitModal modal) {
    modal.onModalDisconnect.subscribe(_onDisconnect);
    modal.onModalUpdate.subscribe(_onUpdate);
    modal.onModalNetworkChange.subscribe(_onNetworkChange);
    _modal = modal;
  }

  Future<IReownAppKitModal> _createModal() async {
    final context = contextResolver();
    if (context == null) {
      throw StateError('WalletConnect needs the app UI to be ready before connecting.');
    }
    ReownAppKitModalNetworks.removeTestNetworks();
    ReownAppKitModalNetworks.addSupportedNetworks(_namespace, networks);
    final modal = ReownAppKitModal(
      context: context,
      projectId: projectId,
      metadata: PairingMetadata(
        name: 'SocialTrader',
        description: 'Copy-trading terminal for Sonic',
        url: appUrl,
        icons: ['$appUrl/icon.png'],
        redirect: const Redirect(native: redirectUri),
      ),
      optionalNamespaces: {
        _namespace: RequiredNamespace(
          chains: networks.map((n) => '$_namespace:${n.chainId}').toList(),
          methods: const [
            'eth_sendTransaction',
            'personal_sign',
            'wallet_switchEthereumChain',
            'wallet_addEthereumChain',
          ],
          events: const ['chainChanged', 'accountsChanged'],
        ),
      },
      disconnectOnDispose: false,
    );
    await modal.init();
    return modal;
  }

  void _onDisconnect(ModalDisconnect? _) => _changes.add(null);

  void _onUpdate(ModalConnect? e) {
    final modal = _modal;
    if (e == null || modal == null) return;
    _changes.add(_accountOf(modal));
  }

  void _onNetworkChange(ModalNetworkChange? e) {
    final modal = _modal;
    if (modal == null || !modal.isConnected) return;
    final account = _accountOf(modal);
    if (account != null) _changes.add(account);
  }

  WalletAccount? _accountOf(IReownAppKitModal modal) {
    final session = modal.session;
    final address = session?.getAddress(_namespace);
    if (session == null || address == null) return null;
    final selected = modal.selectedChain?.chainId;
    final chain = int.tryParse(selected ?? '') ?? int.parse(ReownAppKitModalNetworks.getIdFromChain(session.chainId));
    return WalletAccount(address: address, chainId: chain);
  }

  IReownAppKitModal _connectedModal() {
    final modal = _modal;
    if (modal == null || !modal.isConnected || modal.session == null) {
      throw StateError('WalletConnect session not established. Connect a wallet first.');
    }
    return modal;
  }

  @override
  Future<WalletAccount> connect() async {
    final modal = await _ensureModal();
    final restored = modal.isConnected ? _accountOf(modal) : null;
    if (restored != null) return restored;

    final done = Completer<WalletAccount>();
    void onConnect(ModalConnect? e) {
      final account = _accountOf(modal);
      if (account != null && !done.isCompleted) done.complete(account);
    }

    void onError(ModalError? e) {
      if (e != null && !done.isCompleted) done.completeError(StateError(e.message));
    }

    modal.onModalConnect.subscribe(onConnect);
    modal.onModalError.subscribe(onError);
    try {
      // Resolves when the picker is dismissed, which happens after a successful pairing too.
      await modal.openModalView();
      final account = done.isCompleted ? await done.future : _accountOf(modal);
      if (account == null) throw StateError('Connection cancelled.');
      return account;
    } finally {
      modal.onModalConnect.unsubscribe(onConnect);
      modal.onModalError.unsubscribe(onError);
    }
  }

  @override
  Future<String> sendTransaction({
    required String from,
    required String to,
    required String data,
    required String value,
    required int chainId,
  }) async {
    final modal = _connectedModal();
    final result = await modal.request(
      topic: modal.session!.topic,
      chainId: caip2(chainId),
      request: SessionRequestParams(
        method: 'eth_sendTransaction',
        params: [
          {'from': from, 'to': to, 'data': data, 'value': hexQuantity(value)},
        ],
      ),
    );
    return result.toString();
  }

  @override
  Future<String> personalSign({required String address, required String message}) async {
    final modal = _connectedModal();
    final account = _accountOf(modal);
    final result = await modal.request(
      topic: modal.session!.topic,
      chainId: caip2(account?.chainId ?? int.parse(networks.first.chainId)),
      request: SessionRequestParams(method: 'personal_sign', params: [hexUtf8(message), address]),
    );
    return result.toString();
  }

  @override
  Future<void> switchChain(int chainId) async {
    final modal = _connectedModal();
    final network = networkFor(chainId);
    if (network == null) {
      throw StateError('Chain $chainId is not supported by this app.');
    }
    await modal.requestSwitchToChain(network);
    final now = _accountOf(modal);
    if (now?.chainId != chainId) {
      throw StateError('Wallet did not switch to ${network.name}.');
    }
  }

  @override
  Future<void> disconnect() async {
    final modal = _modal;
    if (modal == null || !modal.isConnected) return;
    await modal.disconnect();
  }
}
