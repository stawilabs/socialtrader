import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:socialtrader/core/api/api_client.dart';

void main() {
  group('Connect JSON client', () {
    test('connectClient_postsJsonToProcedurePath', () async {
      late http.Request seen;
      final client = MockClient((req) async {
        seen = req;
        return http.Response(
          jsonEncode({'pools': []}),
          200,
          headers: {'content-type': 'application/json'},
        );
      });
      final api = ApiClient(baseUrl: 'http://api.test', client: client);

      final pools = await api.listPools();

      expect(pools, isEmpty);
      expect(seen.method, 'POST');
      expect(
        seen.url.toString(),
        'http://api.test/socialtrader.v1.PoolService/ListPools',
      );
      expect(seen.headers['content-type'], startsWith('application/json'));
      expect(jsonDecode(seen.body), <String, dynamic>{});
    });

    test('connectClient_surfacesConnectErrorMessage', () async {
      final client = MockClient(
        (req) async => http.Response(
          jsonEncode({
            'code': 'invalid_argument',
            'message': 'assets must be a positive integer',
          }),
          400,
          headers: {'content-type': 'application/json'},
        ),
      );
      final api = ApiClient(baseUrl: 'http://api.test', client: client);

      await expectLater(
        api.preparePoolDeposit(pool: '0xpool', assets: '-1', receiver: '0xme'),
        throwsA(
          isA<ApiException>()
              .having(
                (e) => e.message,
                'message',
                'assets must be a positive integer',
              )
              .having((e) => e.code, 'code', 'invalid_argument'),
        ),
      );
    });

    test('connectClient_parsesPoolPerformance', () async {
      final client = MockClient(
        (req) async => http.Response(
          jsonEncode({
            'series': [
              {
                'block': '10',
                'at': '2026-11-01T00:00:00Z',
                'navPerShare': '1000000000000000000',
                'nav': '1000',
              },
              {
                'block': '20',
                'at': '2026-11-01T01:00:00Z',
                'navPerShare': '1100000000000000000',
                'nav': '1100',
              },
            ],
            'returnBps': '1000',
            'maxDrawdownBps': '0',
            'asOfBlock': '25',
            'tier': 'finalized',
            'formulaVersion': 'pool-nav-v1',
          }),
          200,
          headers: {'content-type': 'application/json'},
        ),
      );
      final api = ApiClient(baseUrl: 'http://api.test', client: client);

      final perf = await api.getPoolPerformance('0xpool');

      expect(perf.series, hasLength(2));
      expect(perf.series.last.navPerShare, '1100000000000000000');
      expect(perf.returnBps, 1000);
      expect(perf.maxDrawdownBps, 0);
      expect(perf.tier, 'finalized');
      expect(perf.isFinalized, isTrue);
    });

    test('connectClient_agentUsesGet', () async {
      late http.Request seen;
      final client = MockClient((req) async {
        seen = req;
        return http.Response(
          jsonEncode({
            'chain_id': 14601,
            'version': 'lp-1.1.0',
            'network': 'sonic-testnet',
            'markets': [
              {
                'id': 'S_USDC',
                'symbol': 'S/USDC',
                'base_decimals': 18,
                'quote_decimals': 6,
              },
            ],
            'capabilities': {'socialtrader_create_pool': false},
          }),
          200,
          headers: {'content-type': 'application/json'},
        );
      });
      final api = ApiClient(baseUrl: 'http://api.test', client: client);

      final info = await api.agent();

      expect(seen.method, 'GET');
      expect(seen.url.path, '/v1/agent');
      expect(info.chainId, 14601);
      expect(info.network, 'sonic-testnet');
      expect(info.markets.single.id, 'S_USDC');
      expect(info.canCreatePool, isFalse);
    });

    test('connectClient_decodesPoolAndMembership', () async {
      final client = MockClient((req) async {
        if (req.url.path.endsWith('GetPool')) {
          return http.Response(
            jsonEncode({
              'pool': {
                'address': '0xAbC',
                'marketId': 'S_USDC',
                'leader': '0xLeader',
                'roomRef': 'room-1',
                'nav': '2000000000',
                'navPerShare': '1000000000000000000',
                'totalShares': '2000000000',
                'memberCount': 3,
                'performanceFeeBps': 1000,
                'minLeaderSkinBps': 1000,
                'maxTvlQuote': '0',
                'paused': false,
                'asOfBlock': '99',
                'tier': 'indexed',
              },
            }),
            200,
            headers: {'content-type': 'application/json'},
          );
        }
        return http.Response(
          jsonEncode({
            'membership': {
              'pool': '0xAbC',
              'wallet': '0xme',
              'shares': '500000000',
              'shareBps': '2500',
              'valueQuote': '500000000',
              'queuedShares': '0',
            },
          }),
          200,
          headers: {'content-type': 'application/json'},
        );
      });
      final api = ApiClient(baseUrl: 'http://api.test', client: client);

      final pool = await api.getPool('0xAbC');
      final m = await api.getMembership('0xAbC', '0xme');

      expect(pool.leader, '0xLeader');
      expect(pool.memberCount, 3);
      expect(pool.isFinalized, isFalse);
      expect(m.shares, '500000000');
      expect(m.shareBps, 2500);
      expect(m.hasShares, isTrue);
    });
  });
}
