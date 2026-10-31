import 'package:flutter/material.dart';
import 'package:provider/provider.dart';
import 'package:socialtrader/core/theme.dart';
import 'package:socialtrader/features/app_state.dart';
import 'package:socialtrader/widgets/section_header.dart';
import 'package:socialtrader/widgets/stat_chip.dart';
import 'package:socialtrader/widgets/trader_card.dart';

/// Discover: live market ticker + on-chain fill leaderboard (no demo ranks).
class DiscoverScreen extends StatelessWidget {
  const DiscoverScreen({super.key});

  @override
  Widget build(BuildContext context) {
    final state = context.watch<AppState>();
    final book = state.book;
    final last = book?.lastTradePrice ?? '—';
    final bid = book?.bestBid ?? '—';
    final ask = book?.bestAsk ?? '—';

    return RefreshIndicator(
      color: STTheme.accent,
      onRefresh: () async {
        await state.bootstrap();
      },
      child: ListView(
        padding: const EdgeInsets.fromLTRB(16, 16, 16, 100),
        children: [
          Text(
            'Where traders are made',
            style: Theme.of(context).textTheme.headlineSmall?.copyWith(
              fontWeight: FontWeight.w800,
              letterSpacing: -0.3,
            ),
          ),
          const SizedBox(height: 6),
          const Text(
            'Discover on-chain performance. Every fill is settlement truth — not screenshots.',
            style: TextStyle(color: STTheme.muted, height: 1.4),
          ),
          const SizedBox(height: 12),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [
              _trustPill(Icons.verified, 'On-chain settlement'),
              _trustPill(Icons.lock_outline, 'Non-custodial'),
              _trustPill(
                Icons.hub_outlined,
                '${state.markets.length} market(s)',
              ),
              _trustPill(Icons.percent, '0.10% taker'),
            ],
          ),
          const SizedBox(height: 20),
          Card(
            child: Padding(
              padding: const EdgeInsets.all(16),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  SectionHeader(
                    title: '${state.marketLabel} market',
                    trailing: 'On-chain CLOB',
                  ),
                  const SizedBox(height: 12),
                  Wrap(
                    spacing: 8,
                    runSpacing: 8,
                    children: [
                      StatChip(
                        label: 'Last',
                        value: last,
                        color: STTheme.accent,
                      ),
                      StatChip(
                        label: 'Best bid',
                        value: bid,
                        color: STTheme.green,
                      ),
                      StatChip(
                        label: 'Best ask',
                        value: ask,
                        color: STTheme.red,
                      ),
                    ],
                  ),
                  const SizedBox(height: 12),
                  Text(
                    state.flags['trading'] == true
                        ? 'Trading live · 0.10% taker fee (paid by taker)'
                        : 'Trading disabled by flag',
                    style: const TextStyle(color: STTheme.muted, fontSize: 12),
                  ),
                ],
              ),
            ),
          ),
          const SizedBox(height: 24),
          SectionHeader(
            title: 'Top traders',
            trailing: state.leaderboard.isEmpty
                ? 'Waiting for fills'
                : 'On-chain fills',
          ),
          const SizedBox(height: 8),
          Text(
            state.flags['copy'] == true
                ? 'Copy is enabled'
                : 'Ranks from OrderMatched events. Green badge only when verification_tier=finalized. Copy = StrategyPool (flagged).',
            style: const TextStyle(
              color: STTheme.muted,
              fontSize: 12,
              height: 1.35,
            ),
          ),
          const SizedBox(height: 12),
          if (state.leaderboard.isEmpty)
            Card(
              child: Padding(
                padding: const EdgeInsets.all(16),
                child: Text(
                  'No indexed fills yet. Place trades on the Trade tab; the leaderboard updates from chain events.',
                  style: TextStyle(color: STTheme.muted, height: 1.4),
                ),
              ),
            )
          else
            ...state.leaderboard.map((t) {
              final addr = t['address']?.toString() ?? '';
              final handle = addr.length > 10
                  ? '${addr.substring(0, 6)}…${addr.substring(addr.length - 4)}'
                  : addr;
              final fills = t['fill_count']?.toString() ?? '0';
              final vol = t['quote_volume']?.toString() ?? '0';
              final tier = t['verification_tier']?.toString() ?? 'indexed';
              final verified = tier == 'finalized';
              return Padding(
                padding: const EdgeInsets.only(bottom: 10),
                child: TraderCard(
                  handle: handle,
                  subtitle: 'fills $fills · vol $vol · $tier',
                  winRate: '—',
                  pnl: '—',
                  risk: 'Spot',
                  verified: verified,
                  onMimic: () {
                    ScaffoldMessenger.of(context).showSnackBar(
                      SnackBar(
                        content: Text(
                          state.flags['copy'] == true
                              ? 'Opening copy for $handle'
                              : 'Copy trading ships as StrategyPool. View fills on Trade.',
                        ),
                      ),
                    );
                  },
                ),
              );
            }),
          const SizedBox(height: 16),
          Card(
            child: Padding(
              padding: const EdgeInsets.all(16),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  const Text(
                    'Why SocialTrader ≠ screenshot alpha',
                    style: TextStyle(fontWeight: FontWeight.w700),
                  ),
                  const SizedBox(height: 8),
                  _bullet('Orders & fills settle on Sonic CLOB'),
                  _bullet('Vault balances are free / reserved / claimable'),
                  _bullet(
                    'Taker fees paid by taker; makers keep full notional (minus maker bps)',
                  ),
                  _bullet(
                    'Leaderboard from on-chain fills with reorg depth finalization',
                  ),
                ],
              ),
            ),
          ),
        ],
      ),
    );
  }

  static Widget _bullet(String t) => Padding(
    padding: const EdgeInsets.only(bottom: 6),
    child: Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        const Text('✓  ', style: TextStyle(color: STTheme.green)),
        Expanded(
          child: Text(
            t,
            style: const TextStyle(color: STTheme.muted, fontSize: 13),
          ),
        ),
      ],
    ),
  );

  static Widget _trustPill(IconData icon, String label) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
      decoration: BoxDecoration(
        color: STTheme.panelElevated,
        borderRadius: BorderRadius.circular(20),
        border: Border.all(color: STTheme.border),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Icon(icon, size: 14, color: STTheme.accent),
          const SizedBox(width: 6),
          Text(
            label,
            style: const TextStyle(fontSize: 11, color: STTheme.text),
          ),
        ],
      ),
    );
  }
}
