import 'package:flutter/material.dart';
import 'package:provider/provider.dart';
import 'package:socialtrader/core/theme.dart';
import 'package:socialtrader/features/app_state.dart';
import 'package:socialtrader/widgets/section_header.dart';

/// Social feed surface (Invo-style posts / trade talk).
/// Routes exist server-side as FEATURE_DISABLED until L2.
class FeedScreen extends StatelessWidget {
  const FeedScreen({super.key});

  @override
  Widget build(BuildContext context) {
    final flags = context.watch<AppState>().flags;
    final enabled = flags['social'] == true;

    return ListView(
      padding: const EdgeInsets.fromLTRB(16, 16, 16, 100),
      children: [
        Text(
          'Feed',
          style: Theme.of(
            context,
          ).textTheme.headlineSmall?.copyWith(fontWeight: FontWeight.w800),
        ),
        const SizedBox(height: 6),
        const Text(
          'Trade talk, ideas, and verified fill cards — anchored to on-chain facts.',
          style: TextStyle(color: STTheme.muted, height: 1.4),
        ),
        const SizedBox(height: 20),
        Card(
          child: Padding(
            padding: const EdgeInsets.all(20),
            child: Column(
              children: [
                Icon(
                  enabled ? Icons.dynamic_feed : Icons.lock_outline,
                  size: 40,
                  color: enabled ? STTheme.accent : STTheme.muted,
                ),
                const SizedBox(height: 12),
                Text(
                  enabled ? 'Social is live' : 'Coming next',
                  style: const TextStyle(
                    fontWeight: FontWeight.w700,
                    fontSize: 16,
                  ),
                ),
                const SizedBox(height: 8),
                Text(
                  enabled
                      ? 'Load /v1/social/feed'
                      : 'API exposes /v1/social/* behind the social flag. '
                            'UI is ready in this single Flutter codebase — flip the flag when the backend ships.',
                  textAlign: TextAlign.center,
                  style: const TextStyle(
                    color: STTheme.muted,
                    height: 1.4,
                    fontSize: 13,
                  ),
                ),
              ],
            ),
          ),
        ),
        const SizedBox(height: 16),
        const SectionHeader(title: 'Preview cards'),
        const SizedBox(height: 8),
        ..._previews.map(
          (p) => Padding(
            padding: const EdgeInsets.only(bottom: 10),
            child: Card(
              child: ListTile(
                leading: CircleAvatar(
                  backgroundColor: STTheme.panelElevated,
                  child: Text(
                    p.$1[1].toUpperCase(),
                    style: const TextStyle(color: STTheme.accent),
                  ),
                ),
                title: Text(
                  p.$1,
                  style: const TextStyle(fontWeight: FontWeight.w600),
                ),
                subtitle: Text(
                  p.$2,
                  style: const TextStyle(color: STTheme.muted, fontSize: 12),
                ),
                trailing: Container(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 8,
                    vertical: 4,
                  ),
                  decoration: BoxDecoration(
                    color: STTheme.green.withValues(alpha: 0.12),
                    borderRadius: BorderRadius.circular(8),
                  ),
                  child: const Text(
                    'Verified',
                    style: TextStyle(color: STTheme.green, fontSize: 10),
                  ),
                ),
              ),
            ),
          ),
        ),
      ],
    );
  }
}

const _previews = <(String, String)>[
  ('@sonic_scalper', 'Closed S/USDC long · +2.1% · proof pending indexer'),
  ('@depth_maker', 'Resting asks at 2.00 · maker flow'),
];
