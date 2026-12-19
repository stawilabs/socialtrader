import 'package:material_ui/material_ui.dart';
import 'package:flutter/services.dart';
import 'package:provider/provider.dart';
import 'package:socialtrader/core/theme.dart';
import 'package:socialtrader/core/wallet/wallet_backend.dart';
import 'package:socialtrader/core/wallet/wallet_service.dart';
import 'package:socialtrader/features/app_state.dart';

Future<void> showConnectSheet(BuildContext context) {
  return showModalBottomSheet<void>(
    context: context,
    isScrollControlled: true,
    backgroundColor: STTheme.panel,
    shape: const RoundedRectangleBorder(borderRadius: BorderRadius.vertical(top: Radius.circular(16))),
    builder: (_) => const _ConnectSheet(),
  );
}

class _ConnectSheet extends StatefulWidget {
  const _ConnectSheet();

  @override
  State<_ConnectSheet> createState() => _ConnectSheetState();
}

class _ConnectSheetState extends State<_ConnectSheet> {
  final _addrCtrl = TextEditingController();

  @override
  void dispose() {
    _addrCtrl.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final wallet = context.watch<WalletService>();
    final state = context.watch<AppState>();
    final kind = wallet.kind;

    Future<void> connect() async {
      await wallet.connect();
      if (!context.mounted) return;
      if (wallet.isConnected) {
        await state.refreshPortfolio();
        if (context.mounted) Navigator.pop(context);
      } else if (wallet.lastError != null) {
        ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(wallet.lastError!)));
      }
    }

    return Padding(
      padding: EdgeInsets.only(left: 20, right: 20, top: 16, bottom: MediaQuery.viewInsetsOf(context).bottom + 24),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Center(
            child: Container(
              width: 40,
              height: 4,
              decoration: BoxDecoration(color: STTheme.border, borderRadius: BorderRadius.circular(4)),
            ),
          ),
          const SizedBox(height: 16),
          Text('Connect', style: Theme.of(context).textTheme.titleLarge?.copyWith(fontWeight: FontWeight.w700)),
          const SizedBox(height: 6),
          Text(switch (kind) {
            WalletBackendKind.injected => 'Use MetaMask or another injected wallet for full trading.',
            WalletBackendKind.walletConnect =>
              'Pair a mobile wallet over WalletConnect to sign trades here. '
                  'Approve the connection in your wallet app; it reopens for every signature.',
            WalletBackendKind.readOnly =>
              'This build has no WALLETCONNECT_PROJECT_ID, so signing is off here. '
                  'Paste an address to view a portfolio, or use Flutter web with MetaMask to trade.',
          }, style: const TextStyle(color: STTheme.muted, fontSize: 13, height: 1.35)),
          const SizedBox(height: 20),
          if (kind != WalletBackendKind.readOnly)
            FilledButton.icon(
              onPressed: wallet.connecting ? null : connect,
              icon: wallet.connecting
                  ? const SizedBox(width: 16, height: 16, child: CircularProgressIndicator(strokeWidth: 2))
                  : Icon(kind == WalletBackendKind.injected ? Icons.account_balance_wallet : Icons.qr_code_scanner),
              label: Text(
                wallet.connecting
                    ? 'Connecting…'
                    : kind == WalletBackendKind.injected
                    ? 'Connect browser wallet'
                    : 'Connect with WalletConnect',
              ),
            ),
          if (kind != WalletBackendKind.injected) ...[
            if (kind == WalletBackendKind.walletConnect) ...[
              const SizedBox(height: 16),
              const Text('Or view a portfolio without signing', style: TextStyle(color: STTheme.muted, fontSize: 12)),
              const SizedBox(height: 4),
            ],
            TextField(
              controller: _addrCtrl,
              decoration: const InputDecoration(labelText: 'Wallet address (0x…)', hintText: 'View-only'),
              inputFormatters: [FilteringTextInputFormatter.allow(RegExp(r'[0-9a-fxA-F]'))],
            ),
            const SizedBox(height: 12),
            FilledButton.tonal(
              onPressed: () async {
                wallet.setAddress(_addrCtrl.text.trim());
                if (wallet.isConnected) {
                  await state.refreshPortfolio();
                  if (context.mounted) Navigator.pop(context);
                }
              },
              child: const Text('Use address'),
            ),
          ],
          if (wallet.isConnected) ...[
            const SizedBox(height: 16),
            ListTile(
              contentPadding: EdgeInsets.zero,
              title: Text(wallet.shortAddress(), style: const TextStyle(fontFamily: 'monospace')),
              subtitle: Text(wallet.canSign ? 'Connected' : 'View-only', style: const TextStyle(color: STTheme.green)),
              trailing: TextButton(
                onPressed: () async {
                  state.clearBalances();
                  await wallet.disconnect();
                },
                child: const Text('Disconnect'),
              ),
            ),
          ],
          if (wallet.lastError != null) ...[
            const SizedBox(height: 8),
            Text(wallet.lastError!, style: const TextStyle(color: STTheme.red, fontSize: 12)),
          ],
        ],
      ),
    );
  }
}
