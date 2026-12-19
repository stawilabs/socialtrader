import 'package:material_ui/material_ui.dart';
import 'package:socialtrader/core/api/api_client.dart';
import 'package:socialtrader/core/format.dart';
import 'package:socialtrader/core/theme.dart';

/// One trading group in the browser. The green badge means the data is finalized on chain.
class PoolCard extends StatelessWidget {
  const PoolCard({super.key, required this.pool, this.performance, required this.onOpen});

  final Pool pool;
  final PoolPerformance? performance;
  final VoidCallback onOpen;

  @override
  Widget build(BuildContext context) {
    final perf = performance;
    final ret = perf == null || perf.isEmpty ? null : perf.returnBps;
    final finalized = perf?.isFinalized ?? pool.isFinalized;
    final retColor = ret == null ? STTheme.muted : (ret >= 0 ? STTheme.green : STTheme.red);
    return Card(
      child: InkWell(
        onTap: onOpen,
        borderRadius: BorderRadius.circular(12),
        child: Padding(
          padding: const EdgeInsets.all(14),
          child: Row(
            children: [
              CircleAvatar(
                radius: 22,
                backgroundColor: STTheme.panelElevated,
                child: Text(
                  pool.label.isEmpty ? '?' : pool.label[0].toUpperCase(),
                  style: const TextStyle(color: STTheme.accent, fontWeight: FontWeight.w700),
                ),
              ),
              const SizedBox(width: 12),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      children: [
                        Text(pool.label, style: const TextStyle(fontWeight: FontWeight.w700)),
                        const SizedBox(width: 6),
                        Tooltip(
                          message: finalized ? 'Finalized on chain' : 'Indexed, awaiting finality',
                          child: Icon(
                            finalized ? Icons.verified : Icons.hourglass_bottom,
                            size: 14,
                            color: finalized ? Colors.green : STTheme.muted,
                          ),
                        ),
                      ],
                    ),
                    Text(
                      '${pool.memberCount} members · NAV/share ${formatNavPerShare(pool.navPerShare)} · lead ${_short(pool.leader)}',
                      style: const TextStyle(color: STTheme.muted, fontSize: 11),
                    ),
                    const SizedBox(height: 6),
                    Row(
                      children: [
                        _metric('Return', ret == null ? '—' : formatBps(ret), color: retColor),
                        const SizedBox(width: 12),
                        _metric('Max DD', perf == null || perf.isEmpty ? '—' : formatBps(-perf.maxDrawdownBps)),
                        const SizedBox(width: 12),
                        _metric('Fee', '${pool.performanceFeeBps ~/ 100}% of profit'),
                      ],
                    ),
                  ],
                ),
              ),
              const Icon(Icons.chevron_right, color: STTheme.muted),
            ],
          ),
        ),
      ),
    );
  }

  static String _short(String a) => a.length > 10 ? '${a.substring(0, 6)}…${a.substring(a.length - 4)}' : a;

  Widget _metric(String k, String v, {Color color = STTheme.text}) => Column(
    crossAxisAlignment: CrossAxisAlignment.start,
    children: [
      Text(k, style: const TextStyle(color: STTheme.muted, fontSize: 9)),
      Text(
        v,
        style: TextStyle(color: color, fontWeight: FontWeight.w700, fontSize: 12),
      ),
    ],
  );
}
