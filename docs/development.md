# 개발

## 빌드/테스트

```bash
go build -o agent-room ./cmd/agent-room
go vet ./...
go test ./...
```

- SQLite 드라이버: modernc.org/sqlite (순수 Go, CGO 없음)
- 모듈: github.com/dh-kam/agent-room

## doctor (실측)

```bash
./agent-room doctor
./agent-room doctor --quota
./agent-room doctor --stdout
```

- 읽기 전용
- 이메일/토큰 형태 값 마스킹
- 쿼터는 필드 형태만 기록

## 남은 실측

- herdr 실제 명령 형태 (상태/화면/prompt)
- agy MCP 설정 경로 (serverUrl 추정)
- agent-profile usage 실제 출력 대조
- 실브라우저 웹 UI 렌더링

## 다음 단계

- 결정 큐, 머지 큐
- 멀티 머신 실제 배포 (허브 위치/Tailscale 결정 후)
