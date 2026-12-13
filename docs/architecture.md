# 아키텍처

## 구조

```
cmd/agent-room/           얇은 진입점 (bootstrap만 import)
internal/bootstrap/       유일한 composition root
internal/domain/          순수 규칙 (신원, 상태머신, DM 가시성, 요약, 쿼터)
internal/usecase/         허브 유스케이스, 포트에만 의존
internal/adapter/sqlite/  SQLite 저장소, 토큰 인증/발급
internal/adapter/httpapi/ REST/SSE/MCP 핸들러, 웹 UI
internal/adapter/herdr/   herdr 깨우기 실행부
internal/adapter/cli/     sidecar/doctor/init, outbox, 레지스트리
internal/architecture/    의존 방향 검증 테스트
```

## SOLID

- SRP: 파일/타입 단일 책임
- OCP: CLI 스니펫·쿼터 수집기 등록 확장, 기존 switch 수정 없음
- LSP: HerdrRunner/QuotaCollector/포트 계약 테스트
- ISP: Store/Authenticator/TokenIssuer 포트 분리
- DIP: usecase는 포트+domain 의존, bootstrap만 조립

## 원칙

- 이벤트 로그가 진실, 테이블은 projection
- MCP는 어댑터, 코어는 이벤트 로그와 API
- 깨우기는 본문 없이 포인터만 주입
- 동료 메시지는 데이터, 지시 아님
- 할당은 orchestrator/사람만, 에이전트는 제안만
