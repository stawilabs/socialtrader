import 'package:material_ui/material_ui.dart';
import 'package:provider/provider.dart';
import 'package:socialtrader/core/format.dart';
import 'package:socialtrader/core/theme.dart';
import 'package:socialtrader/features/app_state.dart';

/// Commit quote to the selected pool. Nothing is prepared or sent until the user taps Commit.
class JoinCard extends StatefulWidget {
  const JoinCard({super.key, required this.quoteSymbol, required this.quoteDecimals});

  final String quoteSymbol;
  final int quoteDecimals;

  @override
  State<JoinCard> createState() => _JoinCardState();
}

class _JoinCardState extends State<JoinCard> {
  final _amount = TextEditingController();
  String? _error;
  bool _busy = false;

  @override
  void dispose() {
    _amount.dispose();
    super.dispose();
  }

  Future<void> _commit() async {
    final raw = _amount.text.trim();
    if (!isPositiveWholeNumber(raw)) {
      setState(() => _error = 'Enter a positive whole number of ${widget.quoteSymbol} units');
      return;
    }
    setState(() {
      _error = null;
      _busy = true;
    });
    try {
      final hash = await context.read<AppState>().joinPool(raw);
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text('Committed · tx $hash')));
      }
    } catch (e) {
      if (mounted) setState(() => _error = e.toString());
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            const Text('Join this group', style: TextStyle(fontWeight: FontWeight.w700)),
            const SizedBox(height: 6),
            const Text(
              'Commit funds once; the leader trades the shared pool and you hold a proportional share. '
              'Your wallet asks twice: first to let the pool pull the amount, then to deposit it. '
              'You can redeem at any time; redeems queue when the pool is in inventory.',
              style: TextStyle(color: STTheme.muted, fontSize: 12, height: 1.35),
            ),
            const SizedBox(height: 12),
            TextField(
              key: const Key('join-amount'),
              controller: _amount,
              keyboardType: TextInputType.number,
              decoration: InputDecoration(
                labelText: 'Amount (${widget.quoteSymbol} raw units, ${widget.quoteDecimals} decimals)',
                errorText: _error,
              ),
            ),
            const SizedBox(height: 12),
            FilledButton(
              onPressed: _busy ? null : _commit,
              child: _busy
                  ? const SizedBox(height: 18, width: 18, child: CircularProgressIndicator(strokeWidth: 2))
                  : const Text('Commit'),
            ),
            const SizedBox(height: 8),
            const Text(
              'Your wallet signs the deposit. The app never holds keys and never submits without your tap.',
              style: TextStyle(color: STTheme.muted, fontSize: 11),
            ),
          ],
        ),
      ),
    );
  }
}
