import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:provider/provider.dart';
import 'package:socialtrader/core/theme.dart';
import 'package:socialtrader/core/wallet/wallet_service.dart';
import 'package:socialtrader/features/app_state.dart';

Future<void> showConnectSheet(BuildContext context) {
  return showModalBottomSheet<void>(
    context: context,
    isScrollControlled: true,
    backgroundColor: STTheme.panel,
    shape: const RoundedRectangleBorder(
      borderRadius: BorderRadius.vertical(top: Radius.circular(16)),
    ),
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

    return Padding(
      padding: EdgeInsets.only(
        left: 20,
        right: 20,
        top: 16,
        bottom: MediaQuery.viewInsetsOf(context).bottom + 24,
      ),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Center(
            child: Container(
              width: 40,
              height: 4,
              decoration: BoxDecoration(
                color: STTheme.border,
                borderRadius: BorderRadius.circular(4),
              ),
            ),
          ),
          const SizedBox(height: 16),
          Text(
            'Connect',
            style: Theme.of(
              context,
            ).textTheme.titleLarge?.copyWith(fontWeight: FontWeight.w700),
          ),
          const SizedBox(height: 6),
          Text(
            kIsWeb
                ? 'Use MetaMask or another injected wallet for full trading.'
                : 'WalletConnect coming next. For now, paste an address to view portfolio, or use Flutter Web + MetaMask to sign trades.',
            style: const TextStyle(
              color: STTheme.muted,
              fontSize: 13,
              height: 1.35,
            ),
          ),
          const SizedBox(height: 20),
          if (kIsWeb)
            FilledButton.icon(
              onPressed: wallet.connecting
                  ? null
                  : () async {
                      await wallet.connect();
                      if (wallet.isConnected) {
                        await state.refreshPortfolio();
                        if (context.mounted) Navigator.pop(context);
                      } else if (wallet.lastError != null && context.mounted) {
                        ScaffoldMessenger.of(context).showSnackBar(
                          SnackBar(content: Text(wallet.lastError!)),
                        );
                      }
                    },
              icon: wallet.connecting
                  ? const SizedBox(
                      width: 16,
                      height: 16,
                      child: CircularProgressIndicator(strokeWidth: 2),
                    )
                  : const Icon(Icons.account_balance_wallet),
              label: Text(
                wallet.connecting ? 'Connecting…' : 'Connect browser wallet',
              ),
            ),
          if (!kIsWeb) ...[
            TextField(
              controller: _addrCtrl,
              decoration: const InputDecoration(
                labelText: 'Wallet address (0x…)',
                hintText: 'View-only on mobile/desktop for now',
              ),
              inputFormatters: [
                FilteringTextInputFormatter.allow(RegExp(r'[0-9a-fxA-F]')),
              ],
            ),
            const SizedBox(height: 12),
            FilledButton(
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
              title: Text(
                wallet.shortAddress(),
                style: const TextStyle(fontFamily: 'monospace'),
              ),
              subtitle: const Text(
                'Connected',
                style: TextStyle(color: STTheme.green),
              ),
              trailing: TextButton(
                onPressed: () {
                  wallet.disconnect();
                  state.clearBalances();
                },
                child: const Text('Disconnect'),
              ),
            ),
          ],
          if (wallet.lastError != null) ...[
            const SizedBox(height: 8),
            Text(
              wallet.lastError!,
              style: const TextStyle(color: STTheme.red, fontSize: 12),
            ),
          ],
        ],
      ),
    );
  }
}
