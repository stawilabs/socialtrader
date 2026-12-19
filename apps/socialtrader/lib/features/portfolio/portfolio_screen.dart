import 'package:material_ui/material_ui.dart';
import 'package:provider/provider.dart';
import 'package:socialtrader/core/format.dart';
import 'package:socialtrader/core/theme.dart';
import 'package:socialtrader/core/wallet/wallet_service.dart';
import 'package:socialtrader/features/app_state.dart';
import 'package:socialtrader/features/groups/pool_screen.dart';
import 'package:socialtrader/features/wallet/connect_sheet.dart';
import 'package:socialtrader/widgets/section_header.dart';

class PortfolioScreen extends StatefulWidget {
  const PortfolioScreen({super.key});

  @override
  State<PortfolioScreen> createState() => _PortfolioScreenState();
}

class _PortfolioScreenState extends State<PortfolioScreen> {
  String faucetToken = 'USDC';
  final amtCtrl = TextEditingController(text: '10000000000');
  bool busy = false;

  @override
  void dispose() {
    amtCtrl.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final state = context.watch<AppState>();
    final wallet = context.watch<WalletService>();
    final quoteSymbol = state.selectedMarket?.quoteSymbol.isNotEmpty == true
        ? state.selectedMarket!.quoteSymbol
        : 'quote';
    final quoteDecimals = state.selectedMarket?.quoteDecimals ?? 6;

    if (!wallet.isConnected) {
      return Center(
        child: Padding(
          padding: const EdgeInsets.all(24),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              const Icon(Icons.account_balance_wallet_outlined, size: 48, color: STTheme.muted),
              const SizedBox(height: 12),
              const Text('Connect to view your positions', style: TextStyle(fontWeight: FontWeight.w600)),
              const SizedBox(height: 8),
              const Text(
                'Vault balances (free / reserved / claimable) and your shares in trading groups.',
                textAlign: TextAlign.center,
                style: TextStyle(color: STTheme.muted, height: 1.4),
              ),
              const SizedBox(height: 16),
              FilledButton(onPressed: () => showConnectSheet(context), child: const Text('Connect wallet')),
            ],
          ),
        ),
      );
    }

    return ListView(
      padding: const EdgeInsets.fromLTRB(16, 16, 16, 100),
      children: [
        const SectionHeader(title: 'Group positions'),
        const SizedBox(height: 8),
        if (state.myMemberships.isEmpty)
          const Card(
            child: Padding(
              padding: EdgeInsets.all(16),
              child: Text('You hold no shares in any trading group.', style: TextStyle(color: STTheme.muted)),
            ),
          )
        else
          ...state.myMemberships.entries.map((e) {
            final pool = state.pools.where((p) => p.address == e.key).firstOrNull;
            final m = e.value;
            return Card(
              child: ListTile(
                title: Text(pool?.label ?? e.key),
                subtitle: Text('${m.shares} shares · ${formatBps(m.shareBps).replaceFirst('+', '')} of pool'),
                trailing: Text(
                  '${formatUnits(m.valueQuote, quoteDecimals)} $quoteSymbol',
                  style: const TextStyle(fontFamily: 'monospace'),
                ),
                onTap: () =>
                    Navigator.of(context).push(MaterialPageRoute<void>(builder: (_) => PoolScreen(address: e.key))),
              ),
            );
          }),
        const SizedBox(height: 16),
        SectionHeader(title: 'Vault balances', trailing: wallet.shortAddress()),
        const SizedBox(height: 8),
        if (state.balances.isEmpty)
          Card(
            child: Padding(
              padding: const EdgeInsets.all(16),
              child: Column(
                children: [
                  const Text('No balances loaded', style: TextStyle(color: STTheme.muted)),
                  TextButton(onPressed: state.refreshPortfolio, child: const Text('Refresh')),
                ],
              ),
            ),
          )
        else
          ...state.balances.entries.map((e) {
            final b = e.value;
            return Padding(
              padding: const EdgeInsets.only(bottom: 10),
              child: Card(
                child: Padding(
                  padding: const EdgeInsets.all(16),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(e.key, style: const TextStyle(fontWeight: FontWeight.w700, fontSize: 16)),
                      const SizedBox(height: 10),
                      _row('Free', b.free, STTheme.green),
                      _row('Reserved', b.reserved, STTheme.gold),
                      _row('Claimable', b.claimable, STTheme.accent),
                    ],
                  ),
                ),
              ),
            );
          }),
        if (state.isLocalNetwork) ...[
          const SizedBox(height: 8),
          Card(
            child: Padding(
              padding: const EdgeInsets.all(16),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  const SectionHeader(title: 'Onboard (local faucet)', trailing: 'Anvil / mocks only'),
                  const SizedBox(height: 10),
                  InputDecorator(
                    decoration: const InputDecoration(labelText: 'Token'),
                    child: DropdownButtonHideUnderline(
                      child: DropdownButton<String>(
                        value: faucetToken,
                        isExpanded: true,
                        dropdownColor: STTheme.panel,
                        items: const [
                          DropdownMenuItem(value: 'USDC', child: Text('USDC')),
                          DropdownMenuItem(value: 'wS', child: Text('wS')),
                        ],
                        onChanged: (v) => setState(() => faucetToken = v ?? 'USDC'),
                      ),
                    ),
                  ),
                  const SizedBox(height: 8),
                  TextField(
                    controller: amtCtrl,
                    decoration: const InputDecoration(labelText: 'Amount (raw units)'),
                  ),
                  const SizedBox(height: 12),
                  Wrap(
                    spacing: 8,
                    runSpacing: 8,
                    children: [
                      FilledButton.tonal(
                        onPressed: busy ? null : () => _run(context, 'mint'),
                        child: const Text('Mint'),
                      ),
                      FilledButton.tonal(
                        onPressed: busy ? null : () => _run(context, 'approve'),
                        child: const Text('Approve'),
                      ),
                      FilledButton(
                        onPressed: busy ? null : () => _run(context, 'deposit'),
                        child: const Text('Deposit'),
                      ),
                      OutlinedButton(onPressed: busy ? null : () => _claim(context), child: const Text('Claim USDC')),
                    ],
                  ),
                ],
              ),
            ),
          ),
        ],
      ],
    );
  }

  Widget _row(String k, String v, Color c) => Padding(
    padding: const EdgeInsets.only(bottom: 4),
    child: Row(
      children: [
        SizedBox(
          width: 90,
          child: Text(k, style: TextStyle(color: c, fontSize: 13)),
        ),
        Expanded(
          child: Text(
            v,
            style: const TextStyle(fontFamily: 'monospace', fontSize: 12),
            overflow: TextOverflow.ellipsis,
          ),
        ),
      ],
    ),
  );

  String? _tokenAddress(AppState state) {
    final market = state.selectedMarket;
    final addr = faucetToken == 'USDC' ? market?.quote : market?.base;
    return (addr == null || addr.isEmpty) ? null : addr;
  }

  Future<void> _run(BuildContext context, String intent) async {
    final state = context.read<AppState>();
    final wallet = context.read<WalletService>();
    final token = _tokenAddress(state);
    if (token == null) {
      ScaffoldMessenger.of(context)
          .showSnackBar(const SnackBar(content: Text('Token address missing — market catalog not loaded')));
      return;
    }
    setState(() => busy = true);
    try {
      final params = <String, String>{
        'token': token,
        'amount': intent == 'approve'
            ? '115792089237316195423570985008687907853269984665640564039457584007913129639935'
            : amtCtrl.text.trim(),
      };
      if (intent == 'mint') params['to'] = wallet.address!;
      await state.prepareAndSend(intent, params);
    } catch (e) {
      if (context.mounted) ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text('$e')));
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  Future<void> _claim(BuildContext context) async {
    final state = context.read<AppState>();
    final usdc = state.balances['USDC'];
    final token = state.selectedMarket?.quote;
    if (usdc == null || token == null || token.isEmpty || usdc.claimable == '0') {
      ScaffoldMessenger.of(context).showSnackBar(const SnackBar(content: Text('No USDC claimable')));
      return;
    }
    setState(() => busy = true);
    try {
      await state.prepareAndSend('claim_to_free', {'token': token, 'amount': usdc.claimable});
    } catch (e) {
      if (context.mounted) ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text('$e')));
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }
}
