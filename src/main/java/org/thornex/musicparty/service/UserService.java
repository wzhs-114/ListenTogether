package org.thornex.musicparty.service;

import lombok.extern.slf4j.Slf4j;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.context.ApplicationEventPublisher;
import org.springframework.scheduling.annotation.Scheduled;
import org.springframework.stereotype.Service;
import org.springframework.util.StringUtils;
import org.thornex.musicparty.dto.User;
import org.thornex.musicparty.dto.UserSummary;
import org.thornex.musicparty.enums.PlayerAction;
import org.thornex.musicparty.event.SystemMessageEvent;
import org.thornex.musicparty.event.UserCountChangeEvent;

import java.io.File;
import java.util.*;
import java.util.concurrent.ConcurrentHashMap;
import java.util.stream.Collectors;

@Service
@Slf4j
public class UserService {

    // 主存储：Token -> User
    private final Map<String, User> usersByToken = new ConcurrentHashMap<>();

    // 辅助索引：SessionId -> Token (用于快速查找当前发消息的是谁)
    private final Map<String, String> sessionToToken = new ConcurrentHashMap<>();

    private final ApplicationEventPublisher eventPublisher;

    // 只延长成员展示和进出提示。播放、投票和队列继续按原有的在线规则计算。
    private record PendingLeave(long disconnectedAt, long confirmAt) {}
    private final Map<String, PendingLeave> pendingLeaves = new HashMap<>();
    private static final long USER_EXPIRATION_MS = 1 * 60 * 60 * 1000L;
    private static final long LEAVE_DELAY_MS = 10_000;
    private static final long TUNNEL_GRACE_MS = 65_000;
    private static final long SOCKET_CLOSE_LAG_MS = 20_000;
    private final long startedAt = System.currentTimeMillis();
    private final File interruptionFile;

    public UserService(ApplicationEventPublisher eventPublisher,
                       @Value("${app.tunnel-interruption-file:}") String interruptionPath) {
        this.eventPublisher = eventPublisher;
        this.interruptionFile = interruptionPath.isBlank() ? null : new File(interruptionPath);
    }

    /**
     * 处理连接
     * @param sessionId WebSocket Session ID
     * @param tokenFront 前端传来的 Token (可能为空)
     * @param nameFront 前端传来的名字 (可能为空)
     * @return 最终确定的 User 对象
     */
    public User handleConnect(String sessionId, String tokenFront, String nameFront) {
        User user = connectSession(sessionId, tokenFront, nameFront);
        eventPublisher.publishEvent(new UserCountChangeEvent(this, getOnlineUserSummaries().size()));
        return user;
    }

    private synchronized User connectSession(String sessionId, String tokenFront, String nameFront) {
        User user = StringUtils.hasText(tokenFront) ? usersByToken.get(tokenFront) : null;
        if (user != null) {
            if (pendingLeaves.remove(user.getToken()) == null && user.getSessionId() == null && !user.isGuest()) {
                eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.INFO, PlayerAction.USER_JOIN, user.getToken(), null));
            }
            if (user.getSessionId() != null) {
                sessionToToken.remove(user.getSessionId());
            }
            user.setSessionId(sessionId);
        }
        // 2. 新用户注册
        else {
            String newToken = StringUtils.hasText(tokenFront) ? tokenFront : UUID.randomUUID().toString();
            String initialName = StringUtils.hasText(nameFront) ? nameFront : "游客";
            initialName = deduplicateName(initialName);

            user = new User(newToken, sessionId, initialName);
            usersByToken.put(newToken, user);
            log.info("New User Registered: {} (Token: {})", initialName, newToken);
            // 注意：新注册的游客不发加入日志，只有改名后才发
        }

        user.setLastActiveTime(System.currentTimeMillis());
        sessionToToken.put(sessionId, user.getToken());
        return user;
    }

    public Optional<User> disconnectUser(String sessionId) {
        User user = disconnectSession(sessionId);
        if (user == null) return Optional.empty();
        eventPublisher.publishEvent(new UserCountChangeEvent(this, getOnlineUserSummaries().size()));
        return Optional.of(user);
    }

    private synchronized User disconnectSession(String sessionId) {
        String token = sessionToToken.remove(sessionId);
        User user = token == null ? null : usersByToken.get(token);
        // 新连接可能比旧连接的断开事件更早到达。
        if (user == null || !sessionId.equals(user.getSessionId())) return null;
        long now = System.currentTimeMillis();
        user.setSessionId(null);
        user.setLastActiveTime(now);
        pendingLeaves.put(token, new PendingLeave(now, now + LEAVE_DELAY_MS));
        return user;
    }

    // 在原 10 秒确认点检查一次，兼容隧道通知和 WebSocket 断开先后到达。
    // 同一轮掉线只延长一次，持续的隧道抖动不会无限保留已离开的成员。
    public synchronized boolean confirmPendingLeaves(long now) {
        Long interruptedAt = null;
        boolean changed = false;
        var iterator = pendingLeaves.entrySet().iterator();
        while (iterator.hasNext()) {
            var entry = iterator.next();
            PendingLeave leave = entry.getValue();
            if (now < leave.confirmAt()) continue;
            long lost = leave.disconnectedAt();
            if (leave.confirmAt() == lost + LEAVE_DELAY_MS && interruptionFile != null) {
                if (interruptedAt == null) interruptedAt = interruptionFile.lastModified();
                if (interruptedAt >= startedAt && interruptedAt >= lost - SOCKET_CLOSE_LAG_MS
                        && interruptedAt <= leave.confirmAt() && now < lost + TUNNEL_GRACE_MS) {
                    entry.setValue(new PendingLeave(lost, lost + TUNNEL_GRACE_MS));
                    continue;
                }
            }
            iterator.remove();
            changed = true;
            User user = usersByToken.get(entry.getKey());
            if (user != null && !user.isGuest()) {
                eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.INFO, PlayerAction.USER_LEAVE, user.getToken(), null));
            }
        }
        return changed;
    }

    public Optional<User> getUserBySession(String sessionId) {
        String token = sessionToToken.get(sessionId);
        if (token == null) return Optional.empty();
        return Optional.ofNullable(usersByToken.get(token));
    }

    public Optional<User> getUser(String sessionId) {
        return getUserBySession(sessionId);
    }

    // 🟢 改名逻辑：增加查重
    public boolean renameUser(String sessionId, String newName) {
        return getUserBySession(sessionId).map(user -> {
            String rawName = newName.trim();
            // 使用一个新的变量 finalName，确保它不被修改
            String finalName = rawName.length() > 20 ? rawName.substring(0, 20) : rawName;

            if (finalName.isEmpty()) return false;

            // 禁止伪装成 游客
            if (finalName.toLowerCase().startsWith("guest") || finalName.startsWith("游客")) {
                log.warn("Rename failed: Cannot use reserved name '{}'", finalName);
                return false;
            }

            // 检查是否重名 (排除自己)
            boolean exists = usersByToken.values().stream()
                    .anyMatch(u -> u.getName().equalsIgnoreCase(finalName) && !u.getToken().equals(user.getToken()));

            if (exists) {
                log.warn("Rename failed: {} is already taken.", finalName);
                return false;
            }

            String oldName = user.getName();
            boolean wasGuest = user.isGuest();

            log.info("User Renamed: '{}' -> '{}'", oldName, finalName);
            user.setName(finalName);
            user.setGuest(false); // 改名成功，移除游客身份

            // 1. 如果是从游客变成正式用户 -> 发布加入事件
            if (wasGuest) {
                eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.INFO, PlayerAction.USER_JOIN, user.getToken(), null));
            }
            // 2. 如果是正式用户改名 -> 发布系统通知
            else if (!oldName.equals(finalName)) {
                String renameMsg = oldName + " 已更名为 " + finalName;
                eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.INFO, null, "SYSTEM", renameMsg));
            }

            return true;
        }).orElse(false);
    }

    // 辅助：名字去重
    private String deduplicateName(String name) {
        String finalName = name;
        int counter = 1;
        while (isNameTaken(finalName)) {
            finalName = name + "_" + counter++;
        }
        return finalName;
    }

    private boolean isNameTaken(String name) {
        return usersByToken.values().stream().anyMatch(u -> u.getName().equalsIgnoreCase(name));
    }

    public boolean bindAccount(String sessionId, String platform, String accountId) {
        return getUserBySession(sessionId).map(user -> {
            user.getBindings().put(platform, accountId);
            return true;
        }).orElse(false);
    }

    public synchronized List<UserSummary> getOnlineUserSummaries() {
        return usersByToken.values().stream().filter(u -> u.getSessionId() != null)
                .map(UserService::summary).toList();
    }

    // 同一快照拆分在线、重连中两组，避免换会话时同一成员消失或重复。
    public synchronized List<UserSummary> getRoomMembers() {
        return usersByToken.values().stream()
                .filter(u -> u.getSessionId() != null || pendingLeaves.containsKey(u.getToken()))
                .map(UserService::summary).toList();
    }

    private static UserSummary summary(User user) {
        return new UserSummary(user.getToken(), user.getSessionId(), user.getName(), user.isGuest());
    }

    public Set<String> getRecentlyActiveUserTokens() {
        return recentlyActiveAt(System.currentTimeMillis());
    }

    synchronized Set<String> recentlyActiveAt(long now) {
        return usersByToken.values().stream().filter(u -> {
            if (u.getSessionId() != null) return true;
            PendingLeave leave = pendingLeaves.get(u.getToken());
            return !u.isGuest() && leave != null && now < leave.disconnectedAt() + LEAVE_DELAY_MS;
        }).map(User::getToken).collect(Collectors.toSet());
    }

    @Scheduled(fixedRate = 3600000)
    public synchronized void cleanupExpiredUsers() {
        long now = System.currentTimeMillis();
        int initialSize = usersByToken.size();

        // removeIf 是线程安全的 (ConcurrentHashMap)
        usersByToken.entrySet().removeIf(entry -> {
            User user = entry.getValue();
            boolean isOffline = user.getSessionId() == null;
            boolean isExpired = (now - user.getLastActiveTime()) > USER_EXPIRATION_MS;

            if (isOffline && isExpired) {
                log.debug("Cleaning up expired user: {} (Token: {})", user.getName(), user.getToken());
                return true; // 删除
            }
            return false; // 保留
        });

        int finalSize = usersByToken.size();
        if (initialSize != finalSize) {
            log.info("Cleanup Complete. Removed {} expired users. Current memory users: {}", (initialSize - finalSize), finalSize);
        }
    }

    public Optional<User> getUserByToken(String token) {
        return Optional.ofNullable(usersByToken.get(token));
    }
}
