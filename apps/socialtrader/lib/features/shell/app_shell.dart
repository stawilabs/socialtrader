import 'package:flutter/material.dart';
import 'package:provider/provider.dart';
import 'package:socialtrader/core/theme.dart';
import 'package:socialtrader/core/wallet/wallet_service.dart';
import 'package:socialtrader/features/app_state.dart';
import 'package:socialtrader/features/groups/groups_screen.dart';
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
    (Icons.groups_outlined, Icons.groups, 'Groups'),
    (Icons.candlestick_chart_outlined, Icons.candlestick_chart, 'Trade'),
    (Icons.account_balance_wallet_outlined, Icons.account_balance_wallet, 'Portfolio'),
  ];

  @override
  Widget build(BuildContext context) {
    final width = MediaQuery.sizeOf(context).width;
    final wide = width >= 900;
    final state = context.watch<AppState>();
    final wallet = context.watch<WalletService>();

    final pages = [const GroupsScreen(), const TradeScreen(), const PortfolioScreen()];

    final body = Column(
      children: [
        _TopBar(wide: wide),
        if (state.error != null)
          MaterialBanner(
            content: Text(state.error!, style: const TextStyle(fontSize: 13)),
            backgroundColor: STTheme.red.withValues(alpha: 0.15),
            actions: [TextButton(onPressed: () => state.bootstrap(), child: const Text('Retry'))],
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
                      style: Theme.of(
                        context,
                      ).textTheme.labelSmall?.copyWith(color: STTheme.muted, fontWeight: FontWeight.w700),
                    ),
                  ],
                ),
              ),
              destinations: [
                for (final d in _destinations)
                  NavigationRailDestination(icon: Icon(d.$1), selectedIcon: Icon(d.$2), label: Text(d.$3)),
              ],
            ),
            const VerticalDivider(width: 1),
            Expanded(child: SafeArea(bottom: false, child: body)),
          ],
        ),
      );
    }

    return Scaffold(
      body: SafeArea(bottom: false, child: body),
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
              icon: Icon(wallet.isConnected ? Icons.check_circle : Icons.account_balance_wallet),
              label: Text(wallet.isConnected ? wallet.shortAddress() : 'Connect'),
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
    final chain = state.chainId == 0 ? '—' : '${state.chainId}';

    return Container(
      padding: EdgeInsets.fromLTRB(wide ? 24 : 16, 12, wide ? 24 : 16, 12),
      decoration: const BoxDecoration(
        border: Border(bottom: BorderSide(color: STTheme.border)),
        color: STTheme.bg,
      ),
      child: Row(
        children: [
          Flexible(
            child: Text(
              'SocialTrader',
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: Theme.of(context).textTheme.titleMedium?.copyWith(fontWeight: FontWeight.w700, letterSpacing: 0.3),
            ),
          ),
          const SizedBox(width: 8),
          _MarketPicker(wide: wide),
          // The platform chip is informational; phones have no room for it next to the market picker.
          if (wide) ...[
            const SizedBox(width: 8),
            Container(
              padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
              decoration: BoxDecoration(
                color: STTheme.panelElevated,
                borderRadius: BorderRadius.circular(20),
                border: Border.all(color: STTheme.border),
              ),
              child: Text(WalletService.platformLabel(), style: const TextStyle(color: STTheme.muted, fontSize: 11)),
            ),
          ],
          const Spacer(),
          if (state.isLocalNetwork)
            const Padding(
              padding: EdgeInsets.only(right: 12),
              child: Text('LOCAL', style: TextStyle(color: STTheme.gold, fontSize: 11)),
            ),
          if (state.isTradingLive)
            const Padding(
              padding: EdgeInsets.only(right: 10),
              child: Text(
                'LIVE',
                style: TextStyle(color: STTheme.green, fontSize: 11, fontWeight: FontWeight.w700),
              ),
            ),
          Flexible(
            child: Text(
              'chain $chain',
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: const TextStyle(color: STTheme.muted, fontSize: 12),
            ),
          ),
          if (wide) ...[
            const SizedBox(width: 12),
            FilledButton.tonal(
              onPressed: () => showConnectSheet(context),
              child: Text(wallet.isConnected ? wallet.shortAddress() : 'Connect wallet'),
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
      return Text(state.marketLabel, style: const TextStyle(color: STTheme.muted, fontSize: 12));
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
          style: const TextStyle(color: STTheme.text, fontSize: 12, fontWeight: FontWeight.w600),
          items: [for (final m in state.markets) DropdownMenuItem(value: m.id, child: Text(m.symbol))],
          onChanged: (v) {
            if (v != null) state.selectMarket(v);
          },
        ),
      ),
    );
  }
}
