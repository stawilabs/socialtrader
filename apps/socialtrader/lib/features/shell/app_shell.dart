import 'package:flutter/material.dart';
import 'package:provider/provider.dart';
import 'package:socialtrader/core/theme.dart';
import 'package:socialtrader/core/wallet/wallet_service.dart';
import 'package:socialtrader/features/app_state.dart';
import 'package:socialtrader/features/discover/discover_screen.dart';
import 'package:socialtrader/features/feed/feed_screen.dart';
import 'package:socialtrader/features/portfolio/portfolio_screen.dart';
import 'package:socialtrader/features/trade/trade_screen.dart';
import 'package:socialtrader/features/wallet/connect_sheet.dart';

/// Adaptive shell: bottom nav on narrow, rail on wide (web/desktop).
class AppShell extends StatefulWidget {
  const AppShell({super.key});

  @override
  State<AppShell> createState() => _AppShellState();
}

class _AppShellState extends State<AppShell> {
  int index = 0;

  static const _destinations = [
    (Icons.explore_outlined, Icons.explore, 'Discover'),
    (Icons.candlestick_chart_outlined, Icons.candlestick_chart, 'Trade'),
    (
      Icons.account_balance_wallet_outlined,
      Icons.account_balance_wallet,
      'Portfolio',
    ),
    (Icons.dynamic_feed_outlined, Icons.dynamic_feed, 'Feed'),
  ];

  @override
  Widget build(BuildContext context) {
    final width = MediaQuery.sizeOf(context).width;
    final wide = width >= 900;
    final state = context.watch<AppState>();
    final wallet = context.watch<WalletService>();

    final pages = [
      const DiscoverScreen(),
      const TradeScreen(),
      const PortfolioScreen(),
      const FeedScreen(),
    ];

    final body = Column(
      children: [
        _TopBar(wide: wide),
        if (state.error != null)
          MaterialBanner(
            content: Text(state.error!, style: const TextStyle(fontSize: 13)),
            backgroundColor: STTheme.red.withValues(alpha: 0.15),
            actions: [
              TextButton(
                onPressed: () => state.bootstrap(),
                child: const Text('Retry'),
              ),
            ],
          ),
        Expanded(child: pages[index]),
      ],
    );

    if (wide) {
      return Scaffold(
        body: Row(
          children: [
            NavigationRail(
              selectedIndex: index,
              onDestinationSelected: (i) => setState(() => index = i),
              labelType: NavigationRailLabelType.all,
              leading: Padding(
                padding: const EdgeInsets.symmetric(vertical: 16),
                child: Column(
                  children: [
                    const Icon(Icons.bolt, color: STTheme.accent, size: 28),
                    const SizedBox(height: 4),
                    Text(
                      'ST',
                      style: Theme.of(context).textTheme.labelSmall?.copyWith(
                        color: STTheme.muted,
                        fontWeight: FontWeight.w700,
                      ),
                    ),
                  ],
                ),
              ),
              destinations: [
                for (final d in _destinations)
                  NavigationRailDestination(
                    icon: Icon(d.$1),
                    selectedIcon: Icon(d.$2),
                    label: Text(d.$3),
                  ),
              ],
            ),
            const VerticalDivider(width: 1),
            Expanded(child: body),
          ],
        ),
      );
    }

    return Scaffold(
      body: body,
      bottomNavigationBar: NavigationBar(
        selectedIndex: index,
        onDestinationSelected: (i) => setState(() => index = i),
        destinations: [
          for (final d in _destinations)
            NavigationDestination(
              icon: Icon(d.$1),
              selectedIcon: Icon(d.$2, color: STTheme.accent),
              label: d.$3,
            ),
        ],
      ),
      floatingActionButton: wide
          ? null
          : FloatingActionButton.extended(
              onPressed: () => showConnectSheet(context),
              backgroundColor: STTheme.accent,
              foregroundColor: const Color(0xFF041018),
              icon: Icon(
                wallet.isConnected
                    ? Icons.check_circle
                    : Icons.account_balance_wallet,
              ),
              label: Text(
                wallet.isConnected ? wallet.shortAddress() : 'Connect',
              ),
            ),
    );
  }
}

class _TopBar extends StatelessWidget {
  const _TopBar({required this.wide});
  final bool wide;

  @override
  Widget build(BuildContext context) {
    final state = context.watch<AppState>();
    final wallet = context.watch<WalletService>();
    final chain = state.status?['chain_id']?.toString() ?? '—';
    final degraded = state.status?['metrics_degraded'] == true;

    return Container(
      padding: EdgeInsets.fromLTRB(wide ? 24 : 16, 12, wide ? 24 : 16, 12),
      decoration: const BoxDecoration(
        border: Border(bottom: BorderSide(color: STTheme.border)),
        color: STTheme.bg,
      ),
      child: Row(
        children: [
          Text(
            'SocialTrader',
            style: Theme.of(context).textTheme.titleMedium?.copyWith(
              fontWeight: FontWeight.w700,
              letterSpacing: 0.3,
            ),
          ),
          const SizedBox(width: 8),
          _MarketPicker(wide: wide),
          const SizedBox(width: 8),
          Container(
            padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
            decoration: BoxDecoration(
              color: STTheme.panelElevated,
              borderRadius: BorderRadius.circular(20),
              border: Border.all(color: STTheme.border),
            ),
            child: Text(
              WalletService.platformLabel(),
              style: const TextStyle(color: STTheme.muted, fontSize: 11),
            ),
          ),
          if (state.hasOnChainVerification) ...[
            const SizedBox(width: 6),
            const Tooltip(
              message: 'Fills settle on-chain — performance is verifiable',
              child: Icon(Icons.verified, size: 16, color: STTheme.accent),
            ),
          ],
          const Spacer(),
          if (degraded)
            const Padding(
              padding: EdgeInsets.only(right: 12),
              child: Text(
                'DEGRADED',
                style: TextStyle(color: STTheme.gold, fontSize: 11),
              ),
            ),
          if (state.isTradingLive)
            const Padding(
              padding: EdgeInsets.only(right: 10),
              child: Text(
                'LIVE',
                style: TextStyle(
                  color: STTheme.green,
                  fontSize: 11,
                  fontWeight: FontWeight.w700,
                ),
              ),
            ),
          Text(
            'chain $chain',
            style: const TextStyle(color: STTheme.muted, fontSize: 12),
          ),
          if (wide) ...[
            const SizedBox(width: 12),
            FilledButton.tonal(
              onPressed: () => showConnectSheet(context),
              child: Text(
                wallet.isConnected ? wallet.shortAddress() : 'Connect wallet',
              ),
            ),
          ],
        ],
      ),
    );
  }
}

class _MarketPicker extends StatelessWidget {
  const _MarketPicker({required this.wide});
  final bool wide;

  @override
  Widget build(BuildContext context) {
    final state = context.watch<AppState>();
    if (state.markets.isEmpty) {
      return Text(
        state.marketLabel,
        style: const TextStyle(color: STTheme.muted, fontSize: 12),
      );
    }
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8),
      decoration: BoxDecoration(
        color: STTheme.panelElevated,
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: STTheme.border),
      ),
      child: DropdownButtonHideUnderline(
        child: DropdownButton<String>(
          value: state.selectedMarketId,
          dropdownColor: STTheme.panel,
          style: const TextStyle(
            color: STTheme.text,
            fontSize: 12,
            fontWeight: FontWeight.w600,
          ),
          items: [
            for (final m in state.markets)
              DropdownMenuItem(
                value: m['id']?.toString() ?? '',
                child: Text(
                  m['symbol']?.toString() ?? m['id']?.toString() ?? '',
                ),
              ),
          ],
          onChanged: (v) {
            if (v != null) state.selectMarket(v);
          },
        ),
      ),
    );
  }
}
