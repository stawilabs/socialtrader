import 'package:material_ui/material_ui.dart';
import 'package:provider/provider.dart';
import 'package:socialtrader/core/theme.dart';
import 'package:socialtrader/features/app_state.dart';
import 'package:socialtrader/features/groups/pool_screen.dart';
import 'package:socialtrader/widgets/pool_card.dart';
import 'package:socialtrader/widgets/section_header.dart';

/// Browse trading groups (pools). Performance comes from indexed on-chain NAV, nothing else.
class GroupsScreen extends StatelessWidget {
  const GroupsScreen({super.key});

  @override
  Widget build(BuildContext context) {
    final state = context.watch<AppState>();
    return RefreshIndicator(
      color: STTheme.accent,
      onRefresh: state.bootstrap,
      child: ListView(
        padding: const EdgeInsets.fromLTRB(16, 16, 16, 100),
        children: [
          Text(
            'Trading groups',
            style: Theme.of(context).textTheme.headlineSmall
                ?.copyWith(fontWeight: FontWeight.w800, letterSpacing: -0.3),
          ),
          const SizedBox(height: 6),
          const Text(
            'Join a group, commit funds, and the group leader trades the shared pool. Returns are computed only from on-chain NAV.',
            style: TextStyle(color: STTheme.muted, height: 1.4),
          ),
          const SizedBox(height: 20),
          SectionHeader(
            title: 'Groups',
            trailing: state.pools.isEmpty ? '' : '${state.pools.length} on ${state.marketLabel}',
          ),
          const SizedBox(height: 8),
          if (state.error != null)
            Card(
              child: Padding(
                padding: const EdgeInsets.all(16),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(state.error!, style: const TextStyle(color: STTheme.red)),
                    TextButton(onPressed: state.bootstrap, child: const Text('Retry')),
                  ],
                ),
              ),
            )
          else if (state.loading)
            const Padding(
              padding: EdgeInsets.all(24),
              child: Center(child: CircularProgressIndicator()),
            )
          else if (state.pools.isEmpty)
            const Card(
              child: Padding(
                padding: EdgeInsets.all(16),
                child: Text(
                  'No trading groups yet. Groups are created from the chat app by a leader; they appear here once indexed.',
                  style: TextStyle(color: STTheme.muted, height: 1.4),
                ),
              ),
            )
          else
            ...state.pools.map(
              (p) => Padding(
                padding: const EdgeInsets.only(bottom: 10),
                child: PoolCard(
                  pool: p,
                  performance: state.performances[p.address],
                  onOpen: () =>
                      Navigator.of(context)
                          .push(MaterialPageRoute<void>(builder: (_) => PoolScreen(address: p.address))),
                ),
              ),
            ),
        ],
      ),
    );
  }
}
