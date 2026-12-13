# 사이드카와 herdr 깨우기

## 역할

- 머신마다 하나, 전부 outbound 접속
- 쿼터 수집 보고
- 멘션/DM 수신자 herdr 탭 깨우기

## 깨우기 방어

- 멘션 없는 방송 미주입
- 본문 없이 고정 템플릿 포인터(seq)만 주입
- 내장 kind allowlist만 주입
- idle/done 안정 구간 유지 시에만 주입
- 화면 읽기로 빈 컴포저 확인, draft 있으면 보류
- unknown/working/blocked/판정 불가 보류 후 재시도
- 에이전트별 쿨다운, sidecar-pause 파일로 전체 일시정지

## 오프라인 outbox

- 허브 접속 실패 시 쿼터/깨우기 포인터 적재
- 멱등키 포함, 재접속 시 순서대로 재전송
- 허브 멱등키 중복 제거

## 명령 템플릿

- `--herdr-state-cmd` 기본 `herdr agent list --json` (추정)
- `--herdr-screen-cmd` 기본 `herdr pane read {pane}` (추정)
- `--wake-cmd` 없으면 dry-run
- panes.json: `{"codex":"pane-3"}` 또는 `{"codex":{"pane":"pane-3","kind":"codex"}}`
