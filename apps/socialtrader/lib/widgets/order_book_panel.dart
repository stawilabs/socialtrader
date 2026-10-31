import 'package:flutter/material.dart';
import 'package:socialtrader/core/api/api_client.dart';
import 'package:socialtrader/core/theme.dart';
import 'package:socialtrader/widgets/section_header.dart';

class OrderBookPanel extends StatelessWidget {
  const OrderBookPanel({
    super.key,
    required this.book,
    required this.onRefresh,
  });

  final BookSnapshot? book;
  final Future<void> Function() onRefresh;

  @override
  Widget build(BuildContext context) {
    final b = book;
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                const Expanded(
                  child: SectionHeader(title: 'Order book · S/USDC'),
                ),
                IconButton(
                  onPressed: () => onRefresh(),
                  icon: const Icon(
                    Icons.refresh,
                    size: 18,
                    color: STTheme.muted,
                  ),
                  tooltip: 'Refresh',
                ),
              ],
            ),
            Text(
              'Last ${b?.lastTradePrice ?? '—'}  ·  Bid ${b?.bestBid ?? '—'}  ·  Ask ${b?.bestAsk ?? '—'}',
              style: const TextStyle(
                color: STTheme.muted,
                fontSize: 12,
                fontFamily: 'monospace',
              ),
            ),
            const SizedBox(height: 12),
            Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Expanded(
                  child: _side(
                    'Asks',
                    b?.asks.reversed.toList() ?? [],
                    STTheme.red,
                  ),
                ),
                const SizedBox(width: 12),
                Expanded(child: _side('Bids', b?.bids ?? [], STTheme.green)),
              ],
            ),
          ],
        ),
      ),
    );
  }

  Widget _side(String title, List<BookLevel> levels, Color color) {
    final rows = levels.take(8).toList();
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text(
          title,
          style: TextStyle(
            color: color,
            fontSize: 11,
            fontWeight: FontWeight.w700,
          ),
        ),
        const SizedBox(height: 6),
        if (rows.isEmpty)
          const Text(
            'empty',
            style: TextStyle(color: STTheme.muted, fontSize: 12),
          )
        else
          ...rows.map(
            (l) => Padding(
              padding: const EdgeInsets.symmetric(vertical: 2),
              child: Row(
                children: [
                  Expanded(
                    child: Text(
                      l.price,
                      style: TextStyle(
                        color: color,
                        fontFamily: 'monospace',
                        fontSize: 12,
                      ),
                    ),
                  ),
                  Text(
                    l.size,
                    style: const TextStyle(
                      color: STTheme.muted,
                      fontFamily: 'monospace',
                      fontSize: 11,
                    ),
                  ),
                ],
              ),
            ),
          ),
      ],
    );
  }
}
