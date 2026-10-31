import 'package:flutter/material.dart';
import 'package:provider/provider.dart';
import 'package:socialtrader/core/theme.dart';
import 'package:socialtrader/core/wallet/wallet_service.dart';
import 'package:socialtrader/features/app_state.dart';
import 'package:socialtrader/features/wallet/connect_sheet.dart';
import 'package:socialtrader/widgets/order_book_panel.dart';
import 'package:socialtrader/widgets/section_header.dart';

class TradeScreen extends StatefulWidget {
  const TradeScreen({super.key});

  @override
  State<TradeScreen> createState() => _TradeScreenState();
}

class _TradeScreenState extends State<TradeScreen> {
  bool isBuy = true;
  final priceCtrl = TextEditingController(text: '2000000');
  final baseCtrl = TextEditingController(text: '1000000000000000000');
  bool busy = false;

  @override
  void dispose() {
    priceCtrl.dispose();
    baseCtrl.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final state = context.watch<AppState>();
    final wallet = context.watch<WalletService>();
    final wide = MediaQuery.sizeOf(context).width >= 900;

    final form = _TradeForm(
      isBuy: isBuy,
      onSide: (v) => setState(() => isBuy = v),
      priceCtrl: priceCtrl,
      baseCtrl: baseCtrl,
      busy: busy,
      onLimit: () => _submit(context, ioc: false),
      onIoc: () => _submit(context, ioc: true),
      connected: wallet.isConnected,
      onConnect: () => showConnectSheet(context),
    );

    final book = OrderBookPanel(book: state.book, onRefresh: state.refreshBook);

    if (wide) {
      return Padding(
        padding: const EdgeInsets.all(20),
        child: Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Expanded(flex: 5, child: book),
            const SizedBox(width: 16),
            Expanded(flex: 4, child: form),
          ],
        ),
      );
    }

    return ListView(
      padding: const EdgeInsets.fromLTRB(16, 12, 16, 100),
      children: [
        book,
        const SizedBox(height: 16),
        form,
        const SizedBox(height: 16),
        if (state.activityLog.isNotEmpty)
          Card(
            child: Padding(
              padding: const EdgeInsets.all(12),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  const SectionHeader(title: 'Activity'),
                  const SizedBox(height: 8),
                  Text(
                    state.activityLog,
                    style: const TextStyle(
                      fontFamily: 'monospace',
                      fontSize: 11,
                      color: STTheme.muted,
                      height: 1.35,
                    ),
                  ),
                ],
              ),
            ),
          ),
      ],
    );
  }

  Future<void> _submit(BuildContext context, {required bool ioc}) async {
    final state = context.read<AppState>();
    final wallet = context.read<WalletService>();
    if (!wallet.isConnected) {
      await showConnectSheet(context);
      return;
    }
    setState(() => busy = true);
    try {
      await state.prepareAndSend(ioc ? 'place_ioc' : 'place_limit', {
        'side': isBuy ? 'buy' : 'sell',
        'price': priceCtrl.text.trim(),
        'base_amount': baseCtrl.text.trim(),
      });
      if (context.mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(content: Text(ioc ? 'IOC submitted' : 'Limit submitted')),
        );
      }
    } catch (e) {
      state.log('ERR $e');
      if (context.mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(content: Text('$e'), backgroundColor: STTheme.red),
        );
      }
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }
}

class _TradeForm extends StatelessWidget {
  const _TradeForm({
    required this.isBuy,
    required this.onSide,
    required this.priceCtrl,
    required this.baseCtrl,
    required this.busy,
    required this.onLimit,
    required this.onIoc,
    required this.connected,
    required this.onConnect,
  });

  final bool isBuy;
  final ValueChanged<bool> onSide;
  final TextEditingController priceCtrl;
  final TextEditingController baseCtrl;
  final bool busy;
  final VoidCallback onLimit;
  final VoidCallback onIoc;
  final bool connected;
  final VoidCallback onConnect;

  @override
  Widget build(BuildContext context) {
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Builder(
              builder: (ctx) => SectionHeader(
                title: 'Place order',
                trailing: ctx.watch<AppState>().marketLabel,
              ),
            ),
            const SizedBox(height: 8),
            Container(
              padding: const EdgeInsets.all(10),
              decoration: BoxDecoration(
                color: STTheme.bg,
                borderRadius: BorderRadius.circular(10),
                border: Border.all(color: STTheme.border),
              ),
              child: const Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    children: [
                      Icon(
                        Icons.shield_outlined,
                        size: 14,
                        color: STTheme.accent,
                      ),
                      SizedBox(width: 6),
                      Text(
                        'Non-custodial',
                        style: TextStyle(
                          fontWeight: FontWeight.w700,
                          fontSize: 12,
                        ),
                      ),
                    ],
                  ),
                  SizedBox(height: 4),
                  Text(
                    'Your wallet signs every order. We never hold private keys. '
                    'Price = quote per 1e18 base. Unfilled limits lock vault reserves until cancel.',
                    style: TextStyle(
                      color: STTheme.muted,
                      fontSize: 11,
                      height: 1.35,
                    ),
                  ),
                ],
              ),
            ),
            const SizedBox(height: 12),
            SegmentedButton<bool>(
              segments: const [
                ButtonSegment(
                  value: true,
                  label: Text('Buy'),
                  icon: Icon(Icons.arrow_upward, size: 16),
                ),
                ButtonSegment(
                  value: false,
                  label: Text('Sell'),
                  icon: Icon(Icons.arrow_downward, size: 16),
                ),
              ],
              selected: {isBuy},
              onSelectionChanged: (s) => onSide(s.first),
              style: ButtonStyle(
                foregroundColor: WidgetStateProperty.resolveWith((states) {
                  if (states.contains(WidgetState.selected)) {
                    return isBuy ? STTheme.green : STTheme.red;
                  }
                  return STTheme.muted;
                }),
              ),
            ),
            const SizedBox(height: 14),
            TextField(
              controller: priceCtrl,
              keyboardType: TextInputType.number,
              decoration: const InputDecoration(
                labelText: 'Price (quote per 1e18 base)',
                helperText: 'e.g. 2000000 = 2 USDC per wS',
              ),
            ),
            const SizedBox(height: 8),
            TextField(
              controller: baseCtrl,
              keyboardType: TextInputType.number,
              decoration: const InputDecoration(
                labelText: 'Base amount (wei)',
                helperText: '1e18 = 1 wS · lot 1e16',
              ),
            ),
            const SizedBox(height: 16),
            if (!connected)
              FilledButton(
                onPressed: onConnect,
                child: const Text('Connect to trade'),
              )
            else ...[
              FilledButton(
                onPressed: busy ? null : onLimit,
                style: FilledButton.styleFrom(
                  backgroundColor: isBuy ? STTheme.green : STTheme.red,
                  foregroundColor: const Color(0xFF041018),
                ),
                child: busy
                    ? const SizedBox(
                        height: 18,
                        width: 18,
                        child: CircularProgressIndicator(strokeWidth: 2),
                      )
                    : Text(isBuy ? 'Limit buy' : 'Limit sell'),
              ),
              const SizedBox(height: 8),
              OutlinedButton(
                onPressed: busy ? null : onIoc,
                child: const Text('IOC (take liquidity)'),
              ),
            ],
            const SizedBox(height: 10),
            const Text(
              'Orders settle on-chain. API only prepares calldata — your wallet signs.',
              style: TextStyle(
                color: STTheme.muted,
                fontSize: 11,
                height: 1.35,
              ),
            ),
          ],
        ),
      ),
    );
  }
}
