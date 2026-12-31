package service

import (
	"net/netip"
	"time"

	"github.com/aykokindwork/financier_tracker/internal/platform/app/apperr"
	"github.com/aykokindwork/financier_tracker/internal/platform/app/ratelimit"
)

// loginLimit считает неудачные входы.
type loginLimit struct {
	byEmail *ratelimit.Limiter // одна почта с одного адреса. Только почту нельзя: чужой закрыл бы вход хозяину
	byIP    *ratelimit.Limiter // один адрес, любые почты. Больше, потому что за адресом бывает целый офис
}

func newLoginLimit() loginLimit {
	return loginLimit{
		byEmail: ratelimit.New(5, 3*time.Minute),
		byIP:    ratelimit.New(30, time.Minute),
	}
}

// take вызывают до проверки пароля: bcrypt идёт 50 мс, и параллельные запросы проскочили бы мимо счётчика.
func (l loginLimit) take(ip, email string) error {
	ip = network(ip)
	if wait, ok := l.byIP.Take(ip); !ok {
		return apperr.TooManyAttempts(wait)
	}

	if wait, ok := l.byEmail.Take(ip + " " + email); !ok {
		l.byIP.Return(ip)
		return apperr.TooManyAttempts(wait)
	}

	return nil
}

// success: ведро адреса целиком не наполняем, иначе перебор сбрасывали бы входом в свой аккаунт.
func (l loginLimit) success(ip, email string) {
	ip = network(ip)
	l.byEmail.Reset(ip + " " + email)
	l.byIP.Return(ip)
}

// giveBack: пароль не проверили из-за нашей ошибки, попытка не считается.
func (l loginLimit) giveBack(ip, email string) {
	ip = network(ip)
	l.byEmail.Return(ip + " " + email)
	l.byIP.Return(ip)
}

// network: в IPv6 одному человеку выдают сразу целую сеть /64, поэтому считаем её одним адресом.
func network(ip string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil || addr.Unmap().Is4() {
		return ip
	}

	return netip.PrefixFrom(addr.WithZone(""), 64).Masked().String()
}
