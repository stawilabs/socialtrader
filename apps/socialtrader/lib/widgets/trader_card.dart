import 'package:flutter/material.dart';
import 'package:socialtrader/core/theme.dart';

class TraderCard extends StatelessWidget {
  const TraderCard({
    super.key,
    required this.handle,
    required this.subtitle,
    required this.winRate,
    required this.pnl,
    required this.risk,
    required this.onMimic,
    this.verified = false,
  });

  final String handle;
  final String subtitle;
  final String winRate;
  final String pnl;
  final String risk;
  final VoidCallback onMimic;
  final bool verified;

  @override
  Widget build(BuildContext context) {
    final positive = pnl.startsWith('+');
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(14),
        child: Row(
          children: [
            CircleAvatar(
              radius: 22,
              backgroundColor: STTheme.panelElevated,
              child: Text(
                handle.replaceAll('@', '').characters.first.toUpperCase(),
                style: const TextStyle(
                  color: STTheme.accent,
                  fontWeight: FontWeight.w700,
                ),
              ),
            ),
            const SizedBox(width: 12),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    children: [
                      Text(
                        handle,
                        style: const TextStyle(fontWeight: FontWeight.w700),
                      ),
                      if (verified) ...[
                        const SizedBox(width: 6),
                        const Icon(
                          Icons.verified,
                          size: 14,
                          color: STTheme.accent,
                        ),
                      ],
                    ],
                  ),
                  Text(
                    subtitle,
                    style: const TextStyle(color: STTheme.muted, fontSize: 11),
                  ),
                  const SizedBox(height: 6),
                  Row(
                    children: [
                      _metric('Win', winRate),
                      const SizedBox(width: 12),
                      _metric(
                        'PnL',
                        pnl,
                        color: positive ? STTheme.green : STTheme.red,
                      ),
                      const SizedBox(width: 12),
                      _metric('Risk', risk),
                    ],
                  ),
                ],
              ),
            ),
            FilledButton(
              onPressed: onMimic,
              style: FilledButton.styleFrom(
                padding: const EdgeInsets.symmetric(
                  horizontal: 12,
                  vertical: 10,
                ),
                backgroundColor: STTheme.accent,
              ),
              child: const Text('Mimic'),
            ),
          ],
        ),
      ),
    );
  }

  Widget _metric(String k, String v, {Color color = STTheme.text}) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(k, style: const TextStyle(color: STTheme.muted, fontSize: 9)),
        Text(
          v,
          style: TextStyle(
            color: color,
            fontWeight: FontWeight.w700,
            fontSize: 12,
          ),
        ),
      ],
    );
  }
}
