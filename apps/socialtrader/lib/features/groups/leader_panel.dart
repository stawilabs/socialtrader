import 'package:material_ui/material_ui.dart';
import 'package:provider/provider.dart';
import 'package:socialtrader/core/api/api_client.dart';
import 'package:socialtrader/core/format.dart';
import 'package:socialtrader/core/theme.dart';
import 'package:socialtrader/features/app_state.dart';

/// Order entry for the pool leader: everything goes through PrepareLeaderOrder and the wallet.
class LeaderPanel extends StatefulWidget {
  const LeaderPanel({super.key, required this.pool});
  final Pool pool;

  @override
  State<LeaderPanel> createState() => _LeaderPanelState();
}

class _LeaderPanelState extends State<LeaderPanel> {
  bool isBid = true;
  bool ioc = false;
  final price = TextEditingController();
  final size = TextEditingController();
  final orderId = TextEditingController();
  bool busy = false;
  String? error;

  @override
  void initState() {
    super.initState();
    final book = context.read<AppState>().book;
    final best = isBid ? book?.bestAsk : book?.bestBid;
    if (best != null && best != '0' && best.isNotEmpty) price.text = best;
  }

  @override
  void dispose() {
    price.dispose();
    size.dispose();
    orderId.dispose();
    super.dispose();
  }

  Future<void> _run(LeaderOrderRequest req) async {
    setState(() {
      busy = true;
      error = null;
    });
    try {
      final hash = await context.read<AppState>().leaderOrder(req);
      if (mounted) ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text('tx $hash')));
    } catch (e) {
      if (mounted) setState(() => error = e.toString());
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  void _place() {
    if (!isPositiveWholeNumber(price.text) || !isPositiveWholeNumber(size.text)) {
      setState(() => error = 'Price and size must be positive whole numbers');
      return;
    }
    final book = context.read<AppState>().book;
    final hint = isBid ? (book?.bestBid ?? '') : (book?.bestAsk ?? '');
    _run(
      LeaderOrderRequest(
        pool: widget.pool.address,
        kind: ioc ? LeaderOrderKind.ioc : LeaderOrderKind.limit,
        isBid: isBid,
        price: price.text.trim(),
        baseAmount: size.text.trim(),
        hintPrice: ioc ? '' : hint,
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final state = context.watch<AppState>();
    final queued = state.membership?.hasQueued == true || (state.selectedPool?.paused ?? false);
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            const Text('Leader actions', style: TextStyle(fontWeight: FontWeight.w700)),
            const SizedBox(height: 4),
            const Text(
              'You trade the shared pool. Orders rest as the pool; fills change NAV for every member.',
              style: TextStyle(color: STTheme.muted, fontSize: 12),
            ),
            const SizedBox(height: 12),
            Row(
              children: [
                Expanded(
                  child: SegmentedButton<bool>(
                    segments: const [
                      ButtonSegment(value: true, label: Text('Buy')),
                      ButtonSegment(value: false, label: Text('Sell')),
                    ],
                    selected: {isBid},
                    onSelectionChanged: (s) => setState(() => isBid = s.first),
                  ),
                ),
                const SizedBox(width: 8),
                Expanded(
                  child: SegmentedButton<bool>(
                    segments: const [
                      ButtonSegment(value: false, label: Text('Limit')),
                      ButtonSegment(value: true, label: Text('IOC')),
                    ],
                    selected: {ioc},
                    onSelectionChanged: (s) => setState(() => ioc = s.first),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 10),
            TextField(
              key: const Key('leader-price'),
              controller: price,
              decoration: const InputDecoration(labelText: 'Price (quote per 1e18 base)'),
            ),
            const SizedBox(height: 8),
            TextField(
              key: const Key('leader-size'),
              controller: size,
              decoration: const InputDecoration(labelText: 'Size (base raw units)'),
            ),
            const SizedBox(height: 12),
            FilledButton(onPressed: busy ? null : _place, child: Text(ioc ? 'Submit IOC' : 'Place limit')),
            const SizedBox(height: 12),
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: [
                OutlinedButton(
                  onPressed: busy
                      ? null
                      : () => _run(LeaderOrderRequest(pool: widget.pool.address, kind: LeaderOrderKind.claim)),
                  child: const Text('Claim proceeds'),
                ),
                OutlinedButton(
                  onPressed: busy
                      ? null
                      : () {
                          final id = int.tryParse(orderId.text.trim());
                          if (id == null) {
                            setState(() => error = 'Enter the order id to cancel');
                            return;
                          }
                          _run(
                            LeaderOrderRequest(pool: widget.pool.address, kind: LeaderOrderKind.cancel, orderId: id),
                          );
                        },
                  child: const Text('Cancel order'),
                ),
                SizedBox(
                  width: 120,
                  child: TextField(
                    key: const Key('leader-order-id'),
                    controller: orderId,
                    decoration: const InputDecoration(labelText: 'Order id', isDense: true),
                  ),
                ),
                if (queued)
                  OutlinedButton(
                    onPressed: busy
                        ? null
                        : () => _run(
                            LeaderOrderRequest(
                              pool: widget.pool.address,
                              kind: LeaderOrderKind.sellForRedeems,
                              isBid: false,
                              price: price.text.trim(),
                              baseAmount: size.text.trim(),
                            ),
                          ),
                    child: const Text('Sell inventory for redeems'),
                  ),
              ],
            ),
            if (error != null) ...[
              const SizedBox(height: 8),
              Text(error!, style: const TextStyle(color: STTheme.red, fontSize: 12)),
            ],
          ],
        ),
      ),
    );
  }
}
