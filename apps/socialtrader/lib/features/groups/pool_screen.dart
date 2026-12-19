import 'package:material_ui/material_ui.dart';
import 'package:provider/provider.dart';
import 'package:socialtrader/core/api/api_client.dart';
import 'package:socialtrader/core/format.dart';
import 'package:socialtrader/core/theme.dart';
import 'package:socialtrader/core/wallet/wallet_service.dart';
import 'package:socialtrader/features/app_state.dart';
import 'package:socialtrader/features/groups/join_card.dart';
import 'package:socialtrader/features/groups/leader_panel.dart';
import 'package:socialtrader/features/wallet/connect_sheet.dart';
import 'package:socialtrader/widgets/nav_sparkline.dart';
import 'package:socialtrader/widgets/section_header.dart';
import 'package:socialtrader/widgets/stat_chip.dart';

/// One trading group: performance, my position (join / redeem), and the leader's controls.
class PoolScreen extends StatefulWidget {
  const PoolScreen({super.key, required this.address});
  final String address;

  @override
  State<PoolScreen> createState() => _PoolScreenState();
}

class _PoolScreenState extends State<PoolScreen> {
  @override
  void initState() {
    super.initState();
    final state = context.read<AppState>();
    if (state.selectedPool?.address.toLowerCase() != widget.address.toLowerCase()) {
      WidgetsBinding.instance.addPostFrameCallback((_) => state.selectPool(widget.address));
    }
  }

  @override
  Widget build(BuildContext context) {
    final state = context.watch<AppState>();
    final wallet = context.watch<WalletService>();
    final pool = state.selectedPool;
    final market =
        state.markets
            .where((m) => m.id == pool?.marketId || m.marketId.toLowerCase() == (pool?.marketId ?? '').toLowerCase())
            .firstOrNull ??
        state.selectedMarket;
    final quoteSymbol = market?.quoteSymbol.isNotEmpty == true ? market!.quoteSymbol : 'quote';
    final quoteDecimals = market?.quoteDecimals ?? 6;

    return Scaffold(
      appBar: AppBar(title: Text(pool?.label ?? 'Group')),
      body: pool == null
          ? Center(
              child: state.poolLoading
                  ? const CircularProgressIndicator()
                  : Padding(
                      padding: const EdgeInsets.all(24),
                      child: Text(state.poolError ?? 'Group not found', style: const TextStyle(color: STTheme.muted)),
                    ),
            )
          : ListView(
              padding: const EdgeInsets.fromLTRB(16, 16, 16, 100),
              children: [
                if (state.poolError != null)
                  MaterialBanner(
                    content: Text(state.poolError!, style: const TextStyle(fontSize: 13)),
                    backgroundColor: STTheme.red.withValues(alpha: 0.15),
                    actions: [TextButton(onPressed: state.refreshSelectedPool, child: const Text('Retry'))],
                  ),
                _performance(state, pool, quoteSymbol, quoteDecimals),
                const SizedBox(height: 12),
                _position(context, state, wallet, pool, quoteSymbol, quoteDecimals),
                if (pool.isLedBy(wallet.address)) ...[const SizedBox(height: 12), LeaderPanel(pool: pool)],
                const SizedBox(height: 12),
                _facts(pool),
              ],
            ),
    );
  }

  Widget _performance(AppState state, Pool pool, String quoteSymbol, int quoteDecimals) {
    final perf = state.performance;
    final empty = perf == null || perf.isEmpty;
    final color = (perf?.returnBps ?? 0) >= 0 ? STTheme.green : STTheme.red;
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            SectionHeader(
              title: 'Performance',
              trailing: empty
                  ? ''
                  : (perf.isFinalized ? 'finalized · block ${perf.asOfBlock}' : 'indexed · awaiting finality'),
            ),
            const SizedBox(height: 10),
            if (empty)
              const Text(
                'No history yet. NAV points appear after the first deposit or trade is indexed.',
                style: TextStyle(color: STTheme.muted),
              )
            else ...[
              NavSparkline(series: perf.series, color: color),
              const SizedBox(height: 10),
              Wrap(
                spacing: 8,
                runSpacing: 8,
                children: [
                  StatChip(label: 'Return', value: formatBps(perf.returnBps), color: color),
                  StatChip(label: 'Max drawdown', value: formatBps(-perf.maxDrawdownBps), color: STTheme.gold),
                  StatChip(
                    label: 'NAV',
                    value: '${formatUnits(pool.nav, quoteDecimals)} $quoteSymbol',
                    color: STTheme.accent,
                  ),
                  StatChip(label: 'NAV/share', value: formatNavPerShare(pool.navPerShare), color: STTheme.text),
                ],
              ),
            ],
          ],
        ),
      ),
    );
  }

  Widget _position(
    BuildContext context,
    AppState state,
    WalletService wallet,
    Pool pool,
    String quoteSymbol,
    int quoteDecimals,
  ) {
    if (!wallet.isConnected) {
      return Card(
        child: Padding(
          padding: const EdgeInsets.all(16),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              const Text('Connect a wallet to join this group', style: TextStyle(fontWeight: FontWeight.w700)),
              const SizedBox(height: 10),
              FilledButton(onPressed: () => showConnectSheet(context), child: const Text('Connect wallet')),
            ],
          ),
        ),
      );
    }
    final m = state.membership;
    if (m == null) {
      // Unknown position (fetch failed or pending): never present this as "no shares".
      return const Card(
        child: Padding(
          padding: EdgeInsets.all(16),
          child: Text('Your position could not be loaded. Retry above.', style: TextStyle(color: STTheme.muted)),
        ),
      );
    }
    if (!m.hasShares) {
      return JoinCard(quoteSymbol: quoteSymbol, quoteDecimals: quoteDecimals);
    }
    final pct = formatBps(m.shareBps).replaceFirst('+', '');
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            const SectionHeader(title: 'My position'),
            const SizedBox(height: 10),
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: [
                StatChip(label: 'Share of pool', value: pct, color: STTheme.accent),
                StatChip(
                  label: 'Value',
                  value: '${formatUnits(m.valueQuote, quoteDecimals)} $quoteSymbol',
                  color: STTheme.green,
                ),
                StatChip(label: 'Shares', value: m.shares, color: STTheme.text),
              ],
            ),
            if (m.hasQueued) ...[
              const SizedBox(height: 10),
              Text(
                '${m.queuedShares} shares are queued for redemption and will pay out as the pool frees quote.',
                style: const TextStyle(color: STTheme.gold, fontSize: 12),
              ),
            ],
            const SizedBox(height: 12),
            OutlinedButton(onPressed: () => _redeem(context, m.shares), child: const Text('Redeem')),
          ],
        ),
      ),
    );
  }

  Future<void> _redeem(BuildContext context, String shares) async {
    final state = context.read<AppState>();
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Redeem all shares?'),
        content: const Text(
          'You receive your share of the pool in quote, less the performance fee on profit above the high-water mark. '
          'If the pool holds inventory the request queues until the leader frees quote.',
        ),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx, false), child: const Text('Cancel')),
          FilledButton(onPressed: () => Navigator.pop(ctx, true), child: const Text('Redeem')),
        ],
      ),
    );
    if (ok != true) return;
    try {
      final hash = await state.redeemPool(shares);
      if (context.mounted) ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text('tx $hash')));
    } catch (e) {
      if (context.mounted) ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text('$e')));
    }
  }

  Widget _facts(Pool pool) => Card(
    child: Padding(
      padding: const EdgeInsets.all(16),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          const SectionHeader(title: 'About this group'),
          const SizedBox(height: 8),
          _row('Members', '${pool.memberCount}'),
          _row('Leader', pool.leader),
          _row('Performance fee', '${pool.performanceFeeBps ~/ 100}% of profit above high-water mark'),
          _row('Leader skin', 'at least ${pool.minLeaderSkinBps ~/ 100}% of shares'),
          _row('Pool contract', pool.address),
          if (pool.paused) _row('Status', 'PAUSED by governance'),
        ],
      ),
    ),
  );

  Widget _row(String k, String v) => Padding(
    padding: const EdgeInsets.only(bottom: 4),
    child: Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        SizedBox(
          width: 120,
          child: Text(k, style: const TextStyle(color: STTheme.muted, fontSize: 12)),
        ),
        Expanded(
          child: Text(v, style: const TextStyle(fontSize: 12, fontFamily: 'monospace')),
        ),
      ],
    ),
  );
}
