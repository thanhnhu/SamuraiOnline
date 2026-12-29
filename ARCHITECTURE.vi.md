# Samurai Shodown II — Online

*[English](ARCHITECTURE.md) · Tiếng Việt*

Chơi Samurai Shodown II qua internet với rollback netcode, ghép trận tự động và
đục lỗ NAT — không bên nào phải mở cổng trên router.

Kế hoạch ban đầu là viết lại game bằng Unity; hướng đó và những gì cần làm để
quay lại nó được mô tả ở [`README.vi.md`](README.vi.md#b-viết-lại-bằng-unity--kế-hoạch-ban-đầu-vẫn-khả-thi).
Nó bị gác lại vì làm lại vật lý, hộp va chạm và frame data của một game đối
kháng năm 1994 từ con số không là công việc nhiều năm, còn rollback netcode thì
gắn thêm vào khó hơn nhiều so với thừa hưởng sẵn. Fork một engine tương thích
MUGEN đã tích hợp GGPO sẽ tới được bản chơi online nhanh hơn hẳn.

---

## 1. Bố cục

Đây là kho **nhiều module**, không phải monorepo build chung. Mỗi module Go độc
lập và đánh phiên bản riêng.

Gốc của kho git là `SamuraiOnline/`. Mọi thứ thuộc sở hữu SNK nằm **cao hơn một
cấp**, tức nằm ngoài kho theo cấu trúc, chứ không chỉ nhờ `.gitignore`:

```
Samurai/                      thư mục làm việc, không theo dõi bởi git
├── Game/                     dữ liệu game gốc
├── Decompiled code/          kết quả Ghidra dịch ngược SAMURAI2.EXE
├── Samurai.rep/              project Ghidra
├── Screenpack/               art MUGEN của bên thứ ba
├── SamuraiAssets/            sprite do sprtool trích xuất
├── SamuraiShodown-XMatStudio/  đồ án sinh viên, nguồn cho chargen
└── SamuraiOnline/            <- gốc kho git
```

| Đường dẫn | Module | Là gì |
|---|---|---|
| `Ikemen-GO/` | `github.com/ikemen-engine/Ikemen-GO` | Fork của engine. Chạy game. |
| `ggpo/` | `github.com/ikemen-engine/ggpo` | Fork của thư viện rollback. |
| `SamuraiLobby/` | `samurai/lobby` | Máy chủ ghép trận + xuyên NAT. |
| `SamuraiTools/chargen/` | `samurai/chargen` | Dựng nhân vật Ikemen từ bảng animation C++. |
| `SamuraiTools/sprtool/` | `samurai/sprtool` | Dịch ngược và trích xuất sprite của game gốc. |
| `SamuraiTools/stagegen/` | `samurai/stagegen` | Chuyển `.BGR` và `.WAV` do người dùng cung cấp thành stage Ikemen. |
| `SamuraiTools/samgen/` | `samurai/samgen` | Dựng nhân vật Ikemen cho toàn bộ roster SamSho II từ `SAMURAI2.EXE`, `GAME1.PRG` và `.SPR` của chính người dùng. |
| `SamuraiTools/ghidra/` | — | Script Ghidra khôi phục phần mã 68000 đã dịch trong `SAMURAI2.EXE` (xem §5). |
| `deploy/` | — | systemd unit và file cấu hình để chạy lobby như một dịch vụ. |
| `unity-prototype/` | — | Bản Unity làm dở. Giữ lại để tham khảo. |

Cả hai fork đều được **nhúng thẳng** (vendored), không phải submodule: bản
checkout gốc của chúng ở trạng thái detached head và còn thay đổi chưa commit,
nên file được commit trực tiếp vào đây. Commit gốc, để sau này rebase:

| Fork | Nguồn | Commit |
|---|---|---|
| `ggpo/` | `github.com/ikemen-engine/ggpo` | `b08e7d27b7f20d7bb5bf5e20beb655060e82769a` |
| `Ikemen-GO/` | `github.com/ikemen-engine/Ikemen-GO` | nhánh `develop` |

### Vì sao phải fork hai thư viện

Phải fork `ggpo` vì `transport.Connection` tham chiếu tới
`ggpo/internal/messages`, mà Go cấm import package `internal` của module khác.
Cài đặt interface đó từ bên ngoài là bất khả thi — điều này đã được **kiểm
chứng bằng thực nghiệm**, không phải phỏng đoán. Bản fork mang hai thay đổi:

```go
// ggpo/transport/udp.go
func NewUdpWithConn(h MessageHandler, conn net.PacketConn, localPort int) Udp
```

Nó cho phép game trao cho GGPO một socket đã đi qua bước xuyên NAT, thay vì để
GGPO tự mở socket riêng.

```go
// ggpo/internal/polling/poll.go
const MaxLoopSinks = 4 + 32 + 1
```

Bộ đệm loop-sink vốn chỉ có 16 chỗ trong khi `MaxSpectators` khai là 32, nên máy
chủ **panic ngay khi người xem thứ 15 vào**. Một test phát hiện ra; hằng số giờ
đủ chỗ cho mọi endpoint có thể đăng ký vòng lặp.

`Ikemen-GO/go.mod` nối chúng lại:

```
replace github.com/ikemen-engine/ggpo => ../ggpo
```

---

## 2. Một trận đấu được thiết lập ra sao

```mermaid
sequenceDiagram
    participant H as Chủ phòng
    participant L as SamuraiLobby
    participant G as Khách

    H->>L: POST /api/session (mở socket UDP, giữ ấm)
    G->>L: POST /api/session
    H->>L: POST /api/rooms/create
    G->>L: POST /api/rooms/join
    H->>L: POST /api/match/start
    Note over H,G: cả hai poll /api/poll để lấy địa chỉ quan sát được của đối phương

    H->>L: POST /api/relay/allocate (khoá, slot, cổng udp+tcp)
    G->>L: POST /api/relay/allocate (cùng khoá, slot còn lại)

    rect rgb(240,248,255)
    Note over H,G: 1. Đường UDP — input của GGPO
    H-->>G: đục lỗ NAT (IKPUNCH1)
    G-->>H: đục lỗ NAT
    Note over H,G: thất bại thì cả hai gửi qua relay UDP
    end

    rect rgb(255,248,240)
    Note over H,G: 2. Đường TCP — thiết lập trận
    H->>L: nối TCP relay ("IKTCPRLY" + khoá + slot)
    G->>L: nối TCP relay
    L->>L: nối hai luồng lại với nhau
    H-->>G: bắt tay IKEMENGO
    end
```

Hai đường độc lập, vì yêu cầu của chúng khác nhau:

- **UDP** chở input của GGPO. Cực kỳ nhạy với độ trễ, nên luôn ưu tiên đường
  trực tiếp, relay chỉ là phương án cuối.
- **TCP** chở phần thiết lập trận (và nếu tắt rollback thì chở **toàn bộ**
  input). Đường trực tiếp đòi hỏi chủ phòng nhận được kết nối vào, mà đó đúng là
  thứ người ngồi sau NAT không làm được — nên đường qua lobby sẽ thử trực tiếp
  trước rồi mới lùi về relay.

### Ràng buộc phải dùng lại đúng socket

NAT ánh xạ **từng cổng nguồn** riêng biệt. Thăm dò bằng một socket tạm sẽ cho ra
một ánh xạ mà game không bao giờ dùng tới. Vì vậy socket UDP được mở ngay khi
người chơi vào lobby, giữ ấm bằng các gói dò địa chỉ định kỳ, và chỉ được trao
cho GGPO sau khi đã chọn xong đường đi. Đó là lý do `NewUdpWithConn` tồn tại.

---

## 3. Giao thức đường truyền

### Relay UDP (`SamuraiLobby/relay.go`)

| Byte 0 | Nội dung | Chiều |
|---|---|---|
| `0x01` | đệm, tối thiểu 64 byte | client → server, hỏi địa chỉ |
| `0x81` | `[len][ip][port BE16]` | server → client, địa chỉ quan sát được |
| `0x02` | `[khoá 16 byte][slot][dữ liệu]` | client → server, dữ liệu relay |
| — | chỉ `dữ liệu` | server → đối phương, đã bóc header |

Mức tối thiểu 64 byte cho gói hỏi địa chỉ ngăn máy chủ bị lợi dụng làm **bộ
khuếch đại lưu lượng** cho nguồn giả mạo: gói trả lời không bao giờ được lớn hơn
gói hỏi.

Vì relay bóc header trước khi chuyển tiếp, đối phương nhận được payload nguyên
vẹn và GGPO có thể coi địa chỉ relay như thể chính là đối thủ.

### Relay TCP (`SamuraiLobby/tcprelay.go`)

Header cố định 25 byte, sau đó luồng được nối nguyên văn:

```
"IKTCPRLY" [khoá 16 byte] [slot]
```

Khoá chính là khoá đã cấp bởi `/api/relay/allocate`, nên không sinh thêm thông
tin xác thực mới. Khoá lạ bị từ chối — nếu không, hai người lạ chỉ cần thống
nhất một khoá ngẫu nhiên là biến máy chủ thành proxy miễn phí.

### HTTP API (`SamuraiLobby/api.go`)

```
POST /api/session          -> id, token, udpToken, relayHost, relayPort
GET  /api/rooms            -> rooms[]
POST /api/rooms/create     -> room
POST /api/rooms/join       {roomId, spectator}
POST /api/rooms/leave
POST /api/match/start
POST /api/match/manifest   {manifest}  (chỉ chủ phòng)
POST /api/poll             -> self, room, match
POST /api/relay/allocate   -> host, port, tcpPort, key, slot
GET  /healthz
```

Người xem ngồi ở ghế tách biệt với hai ghế người chơi, nên phòng vẫn còn chỗ
trong lúc có người theo dõi. Chỉ chủ phòng được biết người xem ở đâu, vì chỉ chủ
phòng phát khung hình cho họ; và cũng chỉ chủ phòng được công bố manifest cho
biết cần nạp trận đấu nào. Relay chỉ có hai slot nên người xem bị từ chối cấp:
họ đi theo đường UDP đã đục lỗ, hoặc không xem được.

Những quyết định bảo mật đáng giữ:

- IP của client **luôn** lấy từ `RemoteAddr`, không bao giờ lấy từ thân yêu cầu.
  `X-Forwarded-For` chỉ được tin khi bật `-trust-proxy`.
- `udpToken` tách riêng khỏi bearer token của HTTP, nên token đi trên UDP không
  mã hoá không thể dùng lại để tấn công HTTP API.
- Token sinh từ `crypto/rand`.
- Phiên relay bị chặn trần: 64 MiB, nghỉ 60 giây, sống tối đa 2 giờ.

---

## 4. Fork engine — file thêm mới hoặc sửa đổi

| File | Trạng thái | Mục đích |
|---|---|---|
| `src/lobby.go` | mới | Client của lobby. Mọi HTTP chạy ngoài vòng lặp game. |
| `src/netpath/transport.go` | mới | Phiên NAT, đục lỗ, `relayConn` UDP, `DialRelayStream`. Tách package riêng để build được không cần cgo. |
| `src/netpath/handshake.go` | mới | Token hai bên trao đổi trước khi tin luồng thiết lập trận. |
| `src/nettransport.go` | mới | Ánh xạ `netpath` vào `package main` để nơi gọi trong engine không phải sửa. |
| `cmd/netcheck/main.go` | mới | Công cụ độc lập, không cgo, kiểm tra đường mạng giữa hai máy. |
| `src/netplay.go` | sửa | `conn` giờ là `net.Conn`; thêm `AcceptRelayed`/`ConnectRelayed` và cặp ưu tiên trực tiếp `AcceptDirectThenRelay`/`ConnectDirectThenRelay`. |
| `src/rollback.go` | sửa | `InitP1`/`InitP2` gọi `natRemote` và `initGGPOConnection`; thêm `InitSpectator` và `attachSpectators`. |
| `src/script.go` | sửa | `enterNetPlay` dùng chung `netPlayBegin()`. |
| `src/samsho2.go` | mới | Các luật của game gốc mà Ikemen không có: thân người đẩy nhau, trận đấu chạy chậm sau khi trúng đòn, và điểm chạm chính xác của đòn (để đặt tia lửa). Chỉ áp dụng cho nhân vật yêu cầu (hằng `push.step`, map `_iksys_hitslow`). |
| `src/char.go` | sửa | Gọi luật đẩy thân trước luật có sẵn; đi nửa tốc độ khi hai thân chạm nhau. |
| `src/image.go` | sửa | Đọc cả file `.sff` vào bộ nhớ rồi mới phân tích, để nạp nhanh hơn. |
| `src/config.go` | sửa | `Netplay.LobbyURL`, `Netplay.LobbyName`. |
| `src/system.go` | sửa | gọi `lobbyScriptInit(l)`; chạy nhịp chậm sau khi trúng đòn ở mỗi tick. |
| `external/script/lobby.lua` | mới | Màn hình duyệt phòng, lối vào chế độ xem, công bố manifest. |
| `external/script/main.lua` | sửa | Xử lý `lobbybrowser`; `f_connect` nhận thêm vai trò relay. |
| `data/ikemen1/system.def` | sửa | Mục menu `ONLINE LOBBY`. |
| `data/select.def` | sửa | Bỏ các nhân vật mẫu của Ikemen khỏi danh sách. |

### Hàm Lua (`src/lobby.go`)

```
lobbyConnect  lobbyDisconnect  lobbyStatus   lobbyRooms
lobbyCreateRoom  lobbyJoinRoom  lobbyLeaveRoom
lobbyMatch    lobbyMarkPlaying  lobbyEstablishPath
lobbyNatMode  lobbyLocalAddr    lobbyRelayStream  lobbyEnterNetPlay
lobbySpectateRoom  lobbyPublishManifest  lobbyManifest  lobbyEnterSpectate
```

---

## 5. Dây chuyền chuyển đổi asset

### `sprtool` — sprite của game gốc

Định dạng `.SPR` được dịch ngược từ đoạn mã vẽ đã decompile, **không phải đoán**.
Đặc tả đầy đủ nằm ở `/memories/repo/samsho2-formats.md`.

```
Container (magic 0x1053):
  0x00 u16 magic   0x02 u16 count   0x04 u32 dataSize   0x08 n*12 records
Record (12 byte):
  u16 type(0=sprite,1=rỗng)  u16 bank màu  u16 w  u16 h  u32 offset
Pixel (từ FUN_004dc8e0):
  mỗi hàng: [u16 độ dài hàng tính cả tiền tố][các byte điều khiển]
  b & 0x80  -> chuỗi (b & 0x7F) chỉ số màu ghi thẳng
  ngược lại -> bỏ qua b pixel trong suốt
Bảng màu:
  4bpp; bank là chỉ số vào bảng RGB555 4096 mục
  bảng nằm ở GAME1.PRG + 0x14000 (6 ảnh chụp, mỗi ảnh 4096 mục)
```

Kết quả: 12.472 sprite từ 17 file nhân vật, 0 lỗi.

### `chargen` — nhân vật chơi được

Chuyển bảng animation C++ của X-Mat Studio thành một nhân vật Ikemen
(`.def`, `.sff`, `.air`, `.cns`, `.cmd`).

Hai điều rất dễ làm sai, đã được test ghim chặt:

- File `.def` **bắt buộc** phải khai `st = <base>.cns`. Hàm `Compile()` của
  Ikemen chỉ đọc `cmd`, `stcommon` và các khoá khớp `^st[0-9]*$` — **không bao
  giờ** đọc `cns`. Thiếu dòng đó thì mọi state bị bỏ qua trong im lặng và nhân
  vật không có chiêu nào.
- Nhân vật **không được** định nghĩa các state 0/10/11/12/20/40/50/52. Ikemen đã
  có sẵn bản đúng trong `data/common1.cns.zss`, và engine tự điều khiển chuyển
  tiếp giữa chúng (`char.go`, phần "Perform basic actions") — nhưng chỉ khi
  `ctrl` được bật. Định nghĩa đè lên làm hỏng đi lại và đứng dậy.

Các state dùng chung đó còn gọi animation theo **số cố định**, và nhân vật thiếu
một số nào đó sẽ rơi vào state không có hình — nếu state ấy lại chờ `animTime`
thì nó không bao giờ thoát ra. Lỗi này đã cắn hai lần, lần đầu khi đi lại, lần
sau khi đỡ đòn, và **cả hai lần đều phát hiện nhờ chơi thử chứ không phải nhờ
test**. `commonanims_test.go` giờ đọc thẳng các số đó ra từ `common1.cns.zss`
thay vì chép lại, nên một tham chiếu mới sẽ làm hỏng bản build chứ không làm
hỏng trận đấu. `chargen` lấp chỗ trống bằng cách trỏ số thiếu sang khung hình có
sẵn gần nhất; những chuyển tiếp mà engine phải chờ đều được gán thời lượng hữu
hạn rõ ràng.

### `samgen` — roster SamSho II từ game gốc

Bản PC là chương trình 68000 của arcade được dịch tay sang x86. Các routine
hầu như không gọi nhau: routine ghi địa chỉ routine kế tiếp vào object hiện
hành rồi trả về, nên phân tích mặc định của Ghidra chỉ phủ 14% `.text`.
`SamuraiTools/ghidra/SeedTranslatedCode.java` gieo hàm tại mọi con trỏ vào
`.text` (trong dữ liệu hoặc toán hạng lệnh) và lặp tới khi hội tụ: 5.199 hàm,
62,6% `.text`, phần còn lại là bảng. Thanh ghi giả lập nằm ở `0x614DA0`
(D0-D7) và `0x614DC0` (A0-A7); A6 là object hiện hành.

Mọi định dạng dưới đây đọc từ mã, không đoán:

| Gì | Ở đâu | Định dạng |
|---|---|---|
| Script animation | `PLY_xx.PRG` nhúng trong EXE (bảng file ở VA `0x706908`), nạp vào `0x521060` / `0x52B060` | `u32 offset[n]`, rồi các frame: `b0` (bit 0-5 số ô lệnh, 6-7 số mảnh-1), `time`, `u16 flags`, lệnh, `u16 sprite[mảnh]`. Bộ thông dịch `FUN_0041ffc4`. |
| Lệnh | bảng nhảy `0x42014F` | `00` dừng/giữ, `04` lặp, `08`/`0C` gọi một lần (âm thanh/hiệu ứng), `10` đặt `+0x78`, `20` dịch chuyển dx/dy mỗi tick, `24` hộp |
| Hộp | va chạm `FUN_004712b0` | 6 byte: `u16 attr` (bit 7 byte 0 = danh sách đánh `+0x26`, ngược lại danh sách thân `+0x3A`), rồi `a b c d`: x `4a..4a+4b`, y `4c..4c+4d`, lật thành `-(4a+4b)` khi quay trái. Danh sách đánh bị xoá mỗi tick; danh sách thân được giữ. |
| Pivot | `GAME1.PRG + 0x8000`, 3 byte mỗi số sprite toàn cục | x/y có dấu 10 bit; góc trên-trái sprite ở `pos - pivot` |
| Thứ tự mảnh | bảng `0x4204B2`/`0x4204D2`, ưu tiên `0x420214` | danh sách sprite sắp theo ưu tiên bởi `FUN_00420b92` |
| Số sprite | chỉ số bản ghi `.SPR` | toàn cục `0..0x3FFF`; `PLY_n` vẽ từ `F0C(n+1).SPR`, boss dùng thêm `F1400`-`F1A00` |
| Tia trúng đòn | byte thứ hai của thuộc tính hộp `& 0x1F`; bảng `0x4735E7`, 4 byte mỗi loại | {cờ, animation tia lửa, máu (từ `0x80`: khói), 0}, animation thuộc lớp 0x13, hiện ở giữa phần chồng nhau của hai hộp (`0x471882`, task `0x47327E`) |
| Hiệu ứng | bắt đầu từ `0x46C820`, số hiệu trong D0, task ở bảng `0x46C921` | bụi khi ngã `0x46CC21`, bụi khi lao và các animation chạy một lần `0x48C9C3`, bóng mờ, khói, mảnh vỡ. Mỗi object hiện animation của lớp `+0x64`: số của nhân vật, hoặc 0x13 là hình dùng chung |
| Bảng màu trong trận | các ảnh chụp palette trong `GAME1.PRG` | dải 0x00-0x0F lấy từ ảnh 0, 0x20-0xCF từ ảnh 1; vật có bit 3 hoặc 5 của `+0x88` thì chỉ số màu bị cắt còn 9 hoặc 8 bit (`0x4DC825`; dùng cho máu, khi bật tuỳ chọn máu đỏ `0x770AF8`) |
| Sát thương | thuộc tính hộp; luật ở `0x46A722` | 7 bit thấp của byte 0, **chia đôi** (`0x471F5E`), trên thanh máu 128 đơn vị (chém nhẹ 11, chém mạnh 21-22, đá nhẹ 6); x độ hở / 128, độ hở là byte 3 trong bộ mô tả hành động của người bị đánh (128 khi đứng, 147-198 khi đang ra đòn: phản đòn) trừ `0x4A586C[máu/4-1]` (gần chết thì mất ít hơn nhiều). Hộp đầu tiên trong danh sách chạm được sẽ được tính. Đỡ đòn mất 2 hoặc không mất, theo cờ ở `0x4735E7`; thuộc tính `0x4080` (sát thương 0) là hộp kích hoạt đỡ đòn |
| Input người chơi | `0x77FD94` (bố cục BIOS Neo Geo, `FUN_00412790` đổi từ bàn phím/joystick PC sang), mỗi tick `0x45DA57` chép vào object `+0xE9` đang giữ / `+0xEB` vừa nhấn / `+0xED` vừa thả | bit 0 lên, 1 xuống, 2 lùi, 3 tiến (đổi trái/phải khi quay trái, `+0x7F`), 4-7 A B C D. Phím PC chỉ đi vào byte này, phần sau không biết đến phím |
| Bảng lệnh | bộ đọc `0x4A1F52`; con trỏ của nhân vật n ở `0x4D5482 + 4n` | tối đa 32 mục `{u32 bước, u8 cờ, u8 mã, u8 chế độ, u8 handler}`; bước `{u8 mặt nạ, u8 giá trị, u16 frame}` kết thúc bằng mặt nạ 0, khớp khi `(input & mặt nạ) == giá trị` với hướng đang giữ + nút vừa nhấn hoặc vừa thả; cờ bit 0 = giữ bước đầu (tích); chế độ `0xFF` hoặc có kiếm 0 / mất kiếm 1 (`+0xF4`); handler tra ở `0x4A2354` (chiêu ghi mã vào `+0xF7`, hành động hệ thống vào `+0xE6`). Mục sau ghi đè mục trước |
| Script hành động | bộ mô tả `0x46C392`: con trỏ ở `4*((n*2+mất_kiếm)*8+loại)`, rồi 8 byte mỗi mã; bộ chạy `0x46AFCB` | script = các bước `{u32 handler, u16 tham số}` chạy từ `+0xF9`; tham số `< 0x8000` là animation (có `0x4000`: 10 bit thấp); handler tăng `+0xF9` hoặc kết thúc (`0x48D252`, `0x48D277`, ...). Mã loại 1: 0x01/06/0B/10/15/1A đứng A B A+B C D C+D, 0x1F-0x24 đứng xa, 0x02/07/0C/11/16/1B ngồi, 0x03/08/0D/12/17/1C trên không; từ 0x25 là chiêu đặc biệt. Loại cộng thêm `+0xF3` (xa đối thủ) |
| Palette người chơi | `FUN_00422da2`/`FUN_00422fa1`: bảng khe `0x422D90`, bảng con trỏ `0x422F11` | tám palette mỗi người chơi vào bank `0x100`-`0x170`, từ `GAME1.PRG + 0x14200 + 0x200*khe` (`+0x100` cho bộ màu thứ hai) |
| Vật lý | `FUN_0041d500`/`FUN_0041d536` | x/y ở `+0x4E`/`+0x50`, vận tốc `+0x52`/`+0x56` dạng 8.8, gia tốc `+0xD0`/`+0xD2`; mã người chơi dùng mặt đất y `0xE0` |
| Loại hành động | `+0xE7` chọn hàng bộ mô tả (`0x46C392`) | 0 di chuyển/hệ thống (bảng hướng `0x46BFA2`: từ đứng lên 6, xuống 0x0B, lùi 2, tiến 1, chéo lên-lùi 9, chéo lên-tiến 8; từ ngồi thả cần 0x0A), 1 đòn đánh và chiêu, 3 phản ứng trúng đòn (chung), 4 người ném, 5 bị ném, 6 cuối trận. Nút đánh qua `0x46BBA6` |
| Đòn ném | kiểm `0x4AA6EA`, bắt đầu `0x4AAB79` | giữ tiến/lùi + B, A+B, D hoặc C+D (loại nút từ `0x469830`, cho phép theo `0x4AA9B2`) trong tầm ở GAME1 `0x549E32` (theo nhân vật, Haohmaru 59 px); người ném loại 4 / bị ném loại 5, mã từ `0x4AAE13` (B 0, A+B 1, D 2, C+D 3); nạn nhân là Earthquake hay Kuroko luôn nhận 4. Ném trên không (`0x4AAE96`, Nakoruru, Hanzo, Galford, Sieger): giữ xuống + B hoặc A+B, cả hai trên không, đối thủ trong hộp ở `0x4AB42C + 4n`; mã 7/8 (`0x4AB5BC`), 9/10 với nạn nhân lớn |
| Phản ứng theo đòn | `0x471BBA` | phản ứng của nạn nhân = word trong hàng của `0x4AF5B0` (lớp + hạng), hạng = byte 6 bộ mô tả của đòn, lớp = `0x471B99[hi & 0x1F]` với hi là byte cao thuộc tính hộp đánh (chép vào `+0x116` của nạn nhân); nạn nhân đứng +4, hoặc +8 khi hi có bit 7; trên không +12. Đòn thường phần lớn cho 1; chiêu có phản ứng riêng (0x47 bị đánh ngã, 0x82 bị hất cao, 0x4D ...) |
| Phản ứng trúng đòn | tham số `0x4A4D68`, 16 byte mỗi mã loại 3; trượt `0x45DC74` | +0 thời gian khựng (vào `0x770AD4`), +4 tốc độ trượt (`+0xB4`, giảm 0x100 mỗi tick), +6 khựng thêm; mã 1-3 đứng nhẹ/vừa/mạnh (khựng 7/13/23, trượt 9/12/14 tick), 4-6 thấp, 7-9 ngồi, 0x13 bị hất, 0x16 bị đánh ngã |
| Vận tốc | `FUN_0048CA54`, con trỏ bảng của nhân vật n ở `0x4A34E2 + 4n` | `{s16 vx, s16 vy}` mỗi chỉ số; D0 = cờ<<8 \| chỉ số (0x20 tắt: chỉ số + 0x10; 0x10 tắt: trên không; 0x08 sang bước; 0x04 kết thúc; 0x02 chỉ trả giá trị). Chỉ số 0/1 đi tiến/lùi, 2/3/4 nhảy tiến/lùi/thẳng, 5 trọng lực (vy, cộng mỗi tick trên không ở `0x46B4B8`: Haohmaru 131/256, Earthquake 173/256) |
| Đạn | hàm tạo `0x4781C0` (D0 = loại), bảng loại `0x4783E1` (handler 24 bit + byte lớp), 4 ô mỗi người chơi ở `0x770AA6`/`0x770AB6` | task 'TAMA' chép vị trí và hướng của chủ; handler chọn anim theo lực (`+0xF0`) từ bảng riêng và tốc độ từ bảng vận tốc của chủ. Bộ lập lịch (`0x415F6A`) chạy handler rồi routine theo lớp ở `0x416097` (di chuyển, gia tốc, anim) |
| POW và nộ | thanh `0x45DE9B`, cộng khi trúng `0x469F3E`, hệ số sát thương `0x46A8C4` | mỗi lần bị trúng cộng `0x4A5788[n]` (Haohmaru 4) vào thanh `+0xF0`, mỗi tick tăng 1 tới 0x20; đầy thì nộ `0x4A57AC[n]` tick (`+0xB8`, Haohmaru 532), chiêu nộ kết thúc nộ; sát thương x (`0x4A58B0[máu/16-1]`, 0x80..0x99, + `0x4A58C0[n]` khi nộ) / 128 |
| Âm thanh | yêu cầu `0x419EEC` (D0) -> mã `0x419F57[D0]`; trình phát `FUN_004D9620`, `FUN_004D98E0` | `SND_xx.PAT` (nhúng): mục 10 byte `{u16 mã, u16 đầu, u16 cuối, 0, 0}`; mẫu là byte `đầu*0xA6` tới `cuối*0xA6-4` của `DATA/SND_xx.WAV` (8-bit mono 11025 Hz). Kho riêng của nhân vật là `SND_xx`; `SND_17` là hiệu ứng chung |
| Đầu và cuối hiệp | `0x4270ED`, `0x48D809`, `0x48EB15` | hành động loại 6: người thắng từ `0x427163` (0-3 / 4-7), người thua 8, 9 hoặc 0x0B (`0x42707F`), người thắng còn ≤ 0x10/0x80 máu nhận 0x0D; đầu hiệp cả hai vào 0x0C (thế sẵn sàng) |
| Đối thủ máy | task `ENE-SEQ` (`0x48FF02`, tạo khi khởi tạo người chơi nếu bên đó không phải người) | chọn mẫu (`+0x66`) từ bảng có trọng số theo tình huống, rồi chạy từ `0x547318` (mẫu -> kịch bản, 4 lần thử) và `0x548318` (kịch bản: 4 bước {byte input, frame}) vào `+0xE9` của người chơi (`0x4927B0`). Chưa port |
| Mất kiếm | `0x4AFF61` | đặt `+0xF4` (không áp với trùm) và làm rơi kiếm (hiệu ứng 0x38); được gọi từ phản ứng của các chiêu nộ (0x4D, 0x52, 0x50, 0x51, ...). Khi mất kiếm dùng hàng "mất kiếm" của bộ mô tả, đi tới chỗ kiếm + A/B để nhặt (hành động 0x14, `0x46979B`) |

`samgen -game DIR -all -out Ikemen-GO/chars` ghi `ss2_00` ... `ss2_11` (17 nhân
vật): mỗi script thành action `1000 + slot`, đúng thời lượng frame (`time + 1`
tick), hộp thân và hộp đánh, dịch chuyển trong đòn thành `PosAdd`. Các cờ
`-sheet`, `-preview`, `-summary`, `-dump` để kiểm bằng mắt.

Đòn thường của mỗi nhân vật đọc từ bộ mô tả hành động riêng; slot nào không có
hộp đánh trong script của nhân vật đó thì lùi về bố cục chung. (Bảng địa chỉ
làm tay trước đây xếp lệch Haohmaru, Nakoruru và Hanzo; bộ mô tả đã sửa lại.) Các slot
đứng, đi, nhảy, đỡ, trúng đòn cũng lấy từ game (`gameroles.go`): các hành động
di chuyển mà bảng hướng chọn và phản ứng loại 3, truy vết theo từng nhân vật;
`-roles FILE` vẫn ghi đè được.

Chiêu đặc biệt lấy từ bảng lệnh: mỗi mục thành một lệnh `.cmd` (`D, DF, F, x`,
lệnh tích `~15DB, F, x`, đập nút thành nhấn lặp), và mỗi mã hành động thành một
state phát lần lượt các animation trong script. `analyzeStep` giải mã handler
x86 của từng bước (golang.org/x/arch) để biết script dừng ở đâu, dừng khi chạm
đầu script khác, và lấy cả animation do handler tự đặt. Chiêu trên không
(handler 2) là `statetype = A`; chiêu nộ (handler 0x0D-0x0F, đầy POW) cần và tiêu
1000 power; B+C là khiêu khích. Mục chỉ dành cho lúc mất kiếm bị bỏ. `-commands`
in kết quả của một nhân vật; `-moves FILE` vẫn thêm được chiêu bằng tay. Đạn được tìm
và đo bằng cách chạy chính mã của game: `emu.go` thông dịch phần x86 đã dịch
(tập lệnh nó dùng), còn bộ chạy anim, va chạm và tạo task được thay bằng mô
hình của samgen. `proj.go` chạy bước sinh đạn của chiêu với từng frame để biết
khi nào và loại gì, rồi chạy đạn tối đa 120 tick của bộ lập lịch, ghi lại
anim, vị trí, vận tốc. Anim đầu tiên có hộp đánh thành `Projectile` của Ikemen
(vị trí, vận tốc, gia tốc, thời gian sống, sát thương); hiệu ứng không có hộp
đánh bị bỏ. Tốc độ đi, nhảy và trọng lực lấy từ bảng vận tốc.

`TraceAction` chạy trọn một hành động của người chơi như vòng lặp chính (bộ
chạy script `0x46AFCB`, chuyển động, animation) và ghi lại từng tick. Chiêu
đặc biệt dùng bản chạy này khi nó hoàn tất (222/238): state đổi animation và
di chuyển (`PosAdd`) đúng tick của game và kết thúc khi game kết thúc, nên
nhảy, lướt, tiếp đất theo đúng bản gốc; số còn lại lùi về cách đi script. Đòn
ném (`throws.go`) thành state người ném với HitDef không đỡ được, đưa đối thủ
vào state "bị ném" của chính nó (880 + mã, `p2getp1state = 0`); HitDef lấy
thời gian khựng, thời gian và tốc độ trượt, thời gian choáng theo phản ứng mà
từng đòn thực sự gây ra (`reactions.go`); với phản ứng riêng, HitDef đưa nạn
nhân vào state 6000 + mã mà nhân vật nào cũng có: bản chạy phản ứng đó được
truy vết trên chính nó. Handler 0x10 (lệnh dài + nút) là tư thế 300 tick
(animation 82), được sinh đúng như vậy. Chiêu nào đổi khi đối thủ đứng gần
(các chiêu lao của Genjuro) có thêm bản "khi gần", được xét trước trong
40 px. Animation của đạn sau khi hết sát thương thành `projremanim`.

Đòn trúng cũng được giả lập. `TraceDuel` chạy một trận như game: hai người
chơi bằng chính task người chơi của game (`0x45C800`: input, bộ đọc lệnh,
hành động), bộ chạy animation thật (`FUN_0041FFC4`, file PLY nạp ở `0x521060`
+ độ lệch, bảng `0x614E68`/`0x520FE0`, danh sách sprite đặt lại như ở
`0x415E43`) nên danh sách hộp đánh và hộp thân là của game, các task được tạo
(đạn), và task `-ATR CHK` (`0x471576`) tìm và áp dụng đòn trúng. Mỗi chiêu dưới
đất được chạy với đối thủ đứng yên ở khoảng cách tăng dần tới khi trúng; nếu
sau khi trúng người đánh làm khác đi, phần còn lại thành một state nội bộ mà
chiêu chuyển sang khi `MoveHit`, tiếp đúng frame animation đang chạy. Chiêu
không truy vết riêng được thì lấy bản trượt của trận đấu thử.

Các trận đấu thử đó cũng cho âm thanh: mỗi yêu cầu của người đánh thành một
`PlaySnd` đúng tick, yêu cầu ở tick trúng thành `hitsound` của HitDef, và tiếng
nạn nhân sau khi trúng thành giọng cho phản ứng đó (trong state phản ứng riêng;
phản ứng cơ bản qua state -2). Mẫu âm được cắt từ kho vào `.snd` của nhân vật.
Thắng (180/181, một trong hai), thua khi hết giờ (170), hoà (175), thắng khi gần
chết (182) và mở màn (190, thế sẵn sàng) phát script loại 6. POW, nộ và hệ số sát thương chạy trong state -2 (thanh power hiển thị
POW); chiêu nộ cần đang nộ và kết thúc nộ. Phản ứng làm rơi kiếm đặt `var(52)`;
khi tay không, các state dùng animation mất kiếm (đòn thường: hàng mất kiếm của
bộ mô tả; di chuyển: state -3), chiêu cần kiếm bị chặn, và A hoặc B gần chỗ kiếm
rơi để nhặt (state 1500). Chân dung 9000,0 là ô mặt ở màn chọn nhân vật của
game, 9000,1 là tư thế đứng. Màn chọn (`selectart.go`) là của chính game: tranh
nền `B100.BGR` bản ghi 0x23, ô mặt và con trỏ `F1400.SPR` 0x3957-0x3967, vị trí
từ `0x4246EF`. Màn trước trận, sau trận, Continue và Game Over (`screens.go`) do
module Lua `screens.lua` của motif vẽ, đi theo script của game từng tick; hình là
các animation lớp 0x13 (bảng ở `0x520FE0`, offset tính từ `0x521060`).

Thân người và nhịp chậm (`bodies.go`): hộp thân là hộp đẩy của game
(`0x473F3C`); hành động nào có cờ trong bộ mô tả thì không có thân, như chiêu
xẹt của Ukyo chạy xuyên qua đối thủ. Khi trúng đòn, trận đấu dừng cách một tick
trong một thời gian tăng theo sát thương (`0x4A55D8`), nhờ vậy mới kịp nối đòn.
Phần engine nằm ở `src/samsho2.go`.

Hình ảnh lúc trúng đòn cũng lấy từ bảng của game. `attackReaction` trong
`ikemen.go` chọn tư thế nạn nhân (cao hay thấp, nhẹ đến mạnh) theo phản ứng mà
đòn gây ra, không theo sát thương; frame có các hộp gây kết quả khác nhau thì có
mỗi hộp một HitDef, chọn theo khoảng cách. Nạn nhân đang trên không thì văng đi
rồi tiếp đất bằng chân (state 6010-6012). `sparks.go` chạy chính task tia lửa
của game cho từng loại và ghi tia lửa, máu, giọt máu, khói, tia kim loại khi đỡ
thành Explod, vẫn chạy trong lúc khựng; engine truyền điểm chạm và loại qua các
map `_iksys_hitx`, `_iksys_hity`, `_iksys_hitspark`. Chiêu xẹt của Ukyo để lại
bóng mờ (`marker.go`).

Những thứ khác mà chiêu hay phản ứng đưa lên màn hình (bụi, khói, bóng mờ, vỏ đạn,
quả táo của Ukyo, mảnh vũ khí gãy) nằm trong `effects.go`. File này chạy hành động
trong một trận đấu cùng mọi task nó khởi động, ghi hình và vị trí của từng task
theo từng tick, rồi viết mỗi task thành một Explod có đường đi nằm sẵn trong offset
của các frame, nên chuyển động kiểu nào cũng chính xác. Hiệu ứng chỉ có khi trúng
đòn thì vào nhánh trúng đòn, hoặc chờ `MoveHit`. Hiệu ứng do đạn để lại mất đi khi
đạn chạm người. Nếu hiệu ứng có hộp tấn công thì hộp đó không được ghi: chỉ có hình.

Palette lấy từ kho palette người chơi ở trên. Sprite được ghi dạng PNG 8-bit
có palette (SFF định dạng 10): chỉ số 1-128 là tám palette người chơi, 129-255
là màu cố định; cả hai bộ màu của game có trong SFF (1,1 / 1,2) và file
`pal1`/`pal2` `.act`, nên người chơi 2 được đổi màu bằng palette. `paldump` (Windows) vẫn dùng được để chép
palette RAM từ game đang chạy cho `samgen -palram`.

`-register Ikemen-GO/data/select.def` thêm nhân vật (đã đặt tên thật) vào màn
chọn trong một khối có đánh dấu; `-unregister` gỡ khối đó, và CI từ chối
`select.def` còn chứa nó.

### `stagegen` — stage và nhạc do người dùng cung cấp

Giải mã các lớp nền `.BGR` theo cấu trúc tám hàng cho mỗi scanline và cách dùng
chỉ số palette đã tìm ra từ renderer gốc, rồi ghi file `.sff` và `.def` cho
Ikemen. Không asset game nào được theo dõi trong git: đầu ra ở `Ikemen-GO/stages/samsho2/`
được ignore và không được phân phối.

Sân nhà của mỗi nhân vật thành `B0nn` (`nn` = số nhân vật + 1, hệ 16). Các lớp,
kiểu cuộn của lớp xa và palette lấy từ các bảng trong `SAMURAI2.EXE`
(`layout.go`, `stagepal.go`); vị trí, mặt đất (dòng 208/224) và mức zoom ra
0.6875 đã được đối chiếu với frame của game đang chạy. Bản gốc chuyển qua lại
giữa hai mức zoom, còn Ikemen zoom dần theo khoảng cách.

---

## 6. Điều khiển

Bố cục bốn nút của Neo Geo, giống bản arcade gốc.

| Chức năng | Neo Geo | P1 | P2 |
|---|---|---|---|
| Di chuyển | — | W A S D | phím mũi tên |
| Chém nhanh | A | J | KP_1 |
| Chém mạnh | B | K | KP_2 |
| Chém cực mạnh | A+B | L | KP_3 |
| Đá nhanh | C | U | KP_4 |
| Đá mạnh | D | I | KP_5 |
| Đá cực mạnh | C+D | O | KP_6 |
| Nhặt kiếm | — | P | KP_7 |
| Start | — | Space | KP_0 |

Các nút ánh xạ sang `x y z a b c` theo thứ tự MUGEN — đấm ở `x y z`, đá ở
`a b c`. Đảo ngược cặp này là lỗi rất dễ mắc; `keyconfig_test.go` canh chừng nó.
Lưu ý `StringToKeyLUT` chỉ được nạp bởi `initLUTs()`, nên test nào đụng tới tên
phím phải gọi hàm đó trước.

---

## 7. Build và chạy

Build thì cần Linux; trên Windows hoặc dùng bản phát hành sẵn, hoặc build trong
WSL / MSYS2. Đường dẫn tính từ gốc kho. `$GAME` là nơi bạn để bản game của
riêng mình, `$XMAT` là bản checkout của X-Mat Studio — cả hai đều không thuộc
kho này.

```bash
# Engine. Các cờ này là bắt buộc.
cd Ikemen-GO
GOFLAGS=-mod=mod GOEXPERIMENT=arenas CGO_ENABLED=1 go build -o Ikemen_GO_Linux ./src

# Chạy dưới WSLg
DISPLAY=:0 WAYLAND_DISPLAY=wayland-0 XDG_RUNTIME_DIR=/mnt/wslg/runtime-dir \
  ./Ikemen_GO_Linux -p1 jubei -p2 jubei2 -s kfm

# Máy chủ lobby
cd SamuraiLobby
go run . -addr :8080 -relay-addr :8081 -relay-tcp-addr :8081 -relay-host <ip-public>

# Sinh lại nhân vật
cd SamuraiTools/chargen
go run . -src "$XMAT/ModulePlayer.cpp"  -sheet "$XMAT/Game/Assets/Sprites/jubei.png" \
  -out ../../Ikemen-GO/chars/jubei  -name Jubei      -base jubei
```

Thư viện cần để build: `golang-go git pkg-config make nasm yasm build-essential
libxmp-dev libsdl2-dev libgtk-3-dev libavformat-dev libavcodec-dev libavutil-dev
libswresample-dev libswscale-dev libavfilter-dev`

### Chạy test

```bash
(cd SamuraiLobby         && go test ./...)
(cd SamuraiTools/sprtool && go build ./...)
(cd SamuraiTools/chargen && CHARGEN_SOURCE="$XMAT/ModulePlayer.cpp" go test ./...)
(cd Ikemen-GO && GOFLAGS=-mod=mod GOEXPERIMENT=arenas CGO_ENABLED=1 \
  go test ./src/... -count=1 -vet=off)
```

`samgen` còn có các test so bản port với game gốc: một số chạy chính mã trong
EXE bằng bộ giả lập, số khác đọc bản ghi lúc game gốc đang chạy. Chúng cần file
của chính người dùng, không có thì tự bỏ qua:

```bash
(cd SamuraiTools/samgen && SAMSHO2_GAME=/đường/dẫn/Game SAMSHO2_REC=/đường/dẫn/capture/play1 \
  GOFLAGS=-mod=mod go test -count=1 .)
```

### Kiểm tra đường mạng giữa hai máy

Engine liên kết tới SDL, FFmpeg và GTK, nên file test của nó cần khoảng 200 thư
viện chia sẻ và không thể chép sang máy khác. `cmd/netcheck` chỉ import
`src/netpath` — đó chính là lý do package ấy tồn tại: nó thuần Go, nên công cụ
này biên dịch chéo ra **một file duy nhất chạy được ở mọi nơi**.

```bash
cd Ikemen-GO
CGO_ENABLED=0 go build -o netcheck ./cmd/netcheck
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o netcheck.exe ./cmd/netcheck
```

Chạy trên cả hai máy, cùng một lobby và cùng tên phòng:

```bash
./netcheck -lobby http://<may-chu-lobby>:8080 -role host  -room check
./netcheck -lobby http://<may-chu-lobby>:8080 -role guest -room check
```

Nó báo `PUNCHED` hoặc `RELAYED`, và xác nhận luồng thiết lập trận chuyển được
dữ liệu nguyên vẹn. Vì nó chạy đúng đoạn mã mà engine dùng, nên hỏng ở đây là
hỏng thật.

Ngoài ra còn một bài kiểm tra trực tiếp điều khiển chính `LobbyClient` của
engine, mặc định bỏ qua nếu không chỉ định máy chủ:

```bash
SAMURAI_LIVE_LOBBY=http://<may-chu-lobby>:8080 SAMURAI_LIVE_ROLE=host \
  go test ./src -run TestLiveLobby -v -count=1 -vet=off
```

---

## 8. Tình trạng

### Đang chạy được

- Máy chủ lobby: phiên, phòng, ghép trận, poll — 25 test
- Đục lỗ NAT UDP kèm phương án lùi về relay. Đã kiểm chứng giữa hai máy có một
  lớp NAT ở giữa: xuyên được trong khoảng 200–350 ms, luồng thiết lập nguyên vẹn
- Relay TCP cho phần thiết lập trận, ưu tiên trực tiếp rồi mới lùi về relay
- Engine build và chạy được; vào được màn duyệt phòng từ menu chính
- `samgen`: cả 17 nhân vật SamSho II từ dữ liệu gốc, mỗi nhân vật ~500 action
  đúng thời lượng frame và hộp; tất cả nạp và biên dịch được trong engine
  (`samgen_chars_test.go`). Chiêu đặc biệt lấy lệnh và animation từ bảng của game;
  đạn, đòn ném, phản ứng trúng đòn, vai trò và tốc độ cũng từ game.
- `chargen`: Jubei + Jubei 2P, hơn 100 animation, 18 đòn đánh, 3 chiêu đặc biệt
- `sprtool`: giải mã trọn vẹn `.SPR`, trích được 12.472 sprite đúng màu
- Cơ chế SamSho: thanh POW khi trúng đòn, nộ khi POW ≥ 2500, rơi và nhặt kiếm
- Chế độ xem trận, qua `ggpo.NewSpectator`
- CI chạy mỗi lần push (`ci.yml`), build Linux và Windows khi gắn tag (`release.yml`)
- `cmd/netcheck`: chạy đúng phần NAT và relay thật dưới dạng file độc lập không
  cgo, nên kiểm tra được đường mạng từ bất kỳ máy nào

### Chưa chạy được / chưa làm

| Thiếu sót | Ghi chú |
|---|---|
| **Chưa từng thử qua internet** | Đục lỗ NAT chạy được giữa hai máy qua một lớp NAT, nhưng mọi phép thử đến giờ đều trong cùng một mạng LAN. NAT đối xứng hoặc CGNAT — thứ mà phần lớn đường truyền gia đình hiện nay cấp — là bài toán khó hơn nhiều và vẫn chưa được chứng minh. |
| **Bản thân game chưa từng được chơi qua mạng** | `netcheck` chứng minh đường mạng mở được. Nó không nói gì về việc đồng bộ màn chọn nhân vật, hành vi rollback hay lệch trạng thái. |
| **Chiêu theo các lần chạy của game, không chạy mã trực tiếp** | Mỗi chiêu là một lần chạy không trúng (ở xa và sát 40 px) cộng, nếu khác, một lần trúng đối thủ đứng yên; nhánh theo nút đang giữ, theo đối thủ đỡ hay đang trên không, hay theo các đòn trúng sau đi theo đúng nhánh của các lần chạy đó. Mỗi đạn là một anim Ikemen với một tốc độ. Sau tư thế 0x10 game cho đỡ khi tiến trong 15 tick (`+0x113`); Ikemen không có đỡ khi tiến. Chưa kiểm bằng cách chơi thử. |
| **Chưa có AI, màn hình và nhạc của game** | Đối thủ máy là AI của Ikemen: task AI của game chạy được trong bộ giả lập nhưng đứng yên khi thiếu trình tự hiệp đấu xung quanh, nên cách chọn mẫu chưa được port. Màn VS và màn câu nói trước trận, cốt truyện và kết thúc (`END_CV`, ảnh chữ `SQU_xx`) và nhạc chưa chuyển. |
| **Trượt khi trúng đòn cơ bản là trung bình** | Phản ứng cơ bản chạy qua state trúng đòn chung của Ikemen, trượt với một tốc độ; game giảm 0x100 mỗi tick, nên samgen dùng tốc độ cho cùng quãng đường. |
| **Người xem không kiểm tra nội dung** | Người chơi có đối chiếu vân tay nội dung trước trận; người xem thì không. Ai có `select.def` khác chủ phòng sẽ nạp nhầm nhân vật, vì manifest chỉ mang chỉ số trong danh sách. |

---

## 9. Pháp lý

SNK sở hữu Samurai Shodown II và vẫn đang bán nó. Kho này **chỉ được phép** chứa
engine và công cụ. Dữ liệu game, sprite trích xuất, âm thanh trích xuất và file
nhị phân đã dịch ngược **tuyệt đối không được** commit hay phân phối — đúng mô
hình ScummVM / OpenRA: phần mềm thì tự do, còn asset là của chính người dùng.

`.gitignore` cưỡng chế điều này với file mới. Thứ gì đã lỡ nằm trong lịch sử git
thì phải gỡ riêng.
