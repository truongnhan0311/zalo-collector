# Kiểm tra bắt buộc trước khi commit: make test
# TZ=Asia/Ho_Chi_Minh để bắt lỗi giờ địa phương lọt vào dữ liệu (dữ liệu luôn phải là UTC).
export TZ := Asia/Ho_Chi_Minh

.PHONY: test build vet fmt-check

test: fmt-check vet
	timeout 300 go test -race -count=1 ./...
	# Lượt không -race: chạy test đăng nhập mất mạng (bị bỏ qua khi -race vì race nằm trong zcago).
	timeout 300 go test -count=1 -run 'Login' ./internal/source

vet:
	go vet ./...

fmt-check:
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "gofmt cần chạy cho:"; echo "$$out"; exit 1; fi

build:
	mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -o bin/ ./cmd/...
