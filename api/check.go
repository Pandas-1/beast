package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sdslabs/beastv4/core"
	"github.com/sdslabs/beastv4/core/cache"
	"github.com/sdslabs/beastv4/core/config"
	"github.com/sdslabs/beastv4/core/database"
	"github.com/sdslabs/beastv4/core/manager"
	coreUtils "github.com/sdslabs/beastv4/core/utils"
	log "github.com/sirupsen/logrus"
)

// Verifies and creates an entry in the database for successful submission for a challenge.
// @Summary Verifies and creates an entry in the database for successful submission of a challenge.
// @Description Returns success or error response based on the status of completion.
// @Tags Submit
// @Produce json
// @Param chall_id formData string true "ID of challenge"
// @Param instance_id formData string true "Instance ID for challenge"
// @Success 200 {object} api.ChallengeSubmitResponse
// @Failure 400 {object} api.HTTPErrorResp
// @Failure 401 {object} api.HTTPErrorResp
// @Failure 404 {object} api.HTTPErrorResp
// @Failure 500 {object} api.HTTPErrorResp
// @Accept x-www-form-urlencoded,mpfd
// @Security ApiKeyAuth
// @Router /api/check/challenge [post]
func checkFlagHandler(c *gin.Context) {
	startDynamicScoreWorker()

	challId := c.PostForm("chall_id")
	instanceId := c.PostForm("instance_id")
	now := time.Now()

	err, state := coreUtils.CheckTime()
	if err != nil {
		c.JSON(http.StatusBadRequest, HTTPErrorResp{
			Error: err.Error(),
		})
		return
	}
	if state == 0 {
		c.JSON(http.StatusBadRequest, HTTPErrorResp{
			Error: "Competition is yet to start",
		})
		return
	}
	if state == 2 {
		c.JSON(http.StatusBadRequest, HTTPErrorResp{
			Error: "Competition has ended",
		})
		return
	}
	if state != 1 {
		return
	}

	username, err := resolveRequestUsername(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, HTTPErrorResp{
			Error: "Unauthorized user",
		})
		return
	}

	if challId == "" {
		c.JSON(http.StatusBadRequest, HTTPErrorResp{
			Error: "Id of the challenge is a required parameter to process request.",
		})
		return
	}

	if instanceId == "" {
		c.JSON(http.StatusBadRequest, HTTPErrorResp{
			Error: "Instance of id is required",
		})
		return
	}

	user, err := database.QueryFirstUserEntry("username", username)
	if err != nil || user.ID == 0 {
		c.JSON(http.StatusUnauthorized, HTTPErrorResp{
			Error: "Unauthorized user",
		})
		return
	}

	if user.Status == 1 {
		c.JSON(http.StatusUnauthorized, HTTPErrorResp{
			Error: "Banned user",
		})
		return
	}

	parsedChallId, err := strconv.Atoi(challId)
	if err != nil || parsedChallId <= 0 {
		c.JSON(http.StatusBadRequest, HTTPErrorResp{
			Error: "Invalid challenge id.",
		})
		return
	}

	chall, err := database.QueryChallengeEntries("id", strconv.Itoa(parsedChallId))
	if err != nil {
		c.JSON(http.StatusInternalServerError, HTTPErrorResp{
			Error: "DATABASE ERROR while processing the request.",
		})
		return
	}
	if len(chall) == 0 {
		c.JSON(http.StatusNotFound, HTTPErrorResp{
			Error: "Challenge not found.",
		})
		return
	}

	lockManager := GetUserLockManager()
	lockId := fmt.Sprintf("%d_%d", user.ID, parsedChallId)
	if !lockManager.TryLock(lockId) {
		c.JSON(http.StatusOK, ChallengeSubmitResponse{
			Message: "Request already in process",
			Success: false,
		})
		return
	}
	defer lockManager.Unlock(lockId)

	challenge := chall[0]
	if challenge.Status != core.DEPLOY_STATUS["deployed"] {
		c.JSON(http.StatusOK, ChallengeSubmitResponse{
			Message: "Challenge is unavailable",
			Success: false,
		})
		return
	}

	if challenge.PreReqs != "" {
		preReqsStatus, err := database.CheckPreReqsStatus(challenge, user.ID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, HTTPErrorResp{
				Error: "DATABASE ERROR while processing the request.",
			})
			return
		}

		if !preReqsStatus {
			c.JSON(http.StatusOK, ChallengeSubmitResponse{
				Message: "You have not solved the prerequisites of this challenge.",
				Success: false,
			})
			return
		}
	}

	instance, err := cache.GetInstance(instanceId)
	if err != nil {
		if strings.Contains(err.Error(), "instance not found") {
			c.JSON(http.StatusNotFound, HTTPErrorResp{
				Error: "Instance not found",
			})
			return
		}
		c.JSON(http.StatusInternalServerError, HTTPErrorResp{
			Error: "CACHE ERROR while processing the request.",
		})
		return
	}

	if instance.Username != username {
		c.JSON(http.StatusUnauthorized, HTTPErrorResp{
			Error: "Unauthorized user",
		})
		return
	}
	if instance.ChallengeName != challenge.Name {
		c.JSON(http.StatusUnauthorized, HTTPErrorResp{
			Error: "Unauthorized challenge",
		})
		return
	}

	if challenge.CheckerImageId == "" {
		c.JSON(http.StatusBadRequest, HTTPErrorResp{
			Error: "This challenge has no checker.",
		})
		return
	}

	attempt, err := database.ReserveSubmissionAttempt(user.ID, challenge.ID, challenge.MaxAttemptLimit, "", now)


	if err != nil {
		c.JSON(http.StatusInternalServerError, HTTPErrorResp{
			Error: "DATABASE ERROR while processing the request.",
		})
		return
	}
	switch attempt.Status {
	case database.SubmissionAttemptAlreadySolved:
		c.JSON(http.StatusOK, ChallengeSubmitResponse{
			Message: "Challenge has already been solved.",
			Success: false,
		})
		return
	case database.SubmissionAttemptMaxAttempts:
		c.JSON(http.StatusOK, ChallengeSubmitResponse{
			Message: "You have reached the maximum number of tries for this challenge.",
			Success: false,
		})
		return
	}

	result, err := manager.RunChallengeChecker(&challenge, instance)
	if err != nil {
		log.Errorf("checker for challenge %s failed to run on instance %s: %v", challenge.Name, instance.InstanceID, err)
		c.JSON(http.StatusInternalServerError, HTTPErrorResp{
			Error: "CHECKER ERROR: the check could not be run, please contact the organizers.",
		})
		return
	}

	if result.ExitCode != 0 {
		log.Infof("check failed for challenge %s, instance %s, exit code %d: %q", challenge.Name, instance.InstanceID, result.ExitCode, result.Output)
		c.JSON(http.StatusOK, ChallengeSubmitResponse{
			Message: fmt.Sprintf("Challenge check failed with EXIT CODE: %v", result.ExitCode),
			Success: false,
		})
		return
	}

	wonSolveRace, err := database.MarkSubmissionSolved(user.ID, challenge.ID, "", false, now)
	if err != nil {
		c.JSON(http.StatusInternalServerError, HTTPErrorResp{
			Error: "DATABASE ERROR while processing the request.",
		})
		return
	}
	if !wonSolveRace {
		c.JSON(http.StatusOK, ChallengeSubmitResponse{
			Message: "Challenge has already been solved.",
			Success: false,
		})
		return
	}

	challengePoints := challenge.Points
	if err := database.AwardUserScore(user.ID, int64(challengePoints)); err != nil {
		c.JSON(http.StatusInternalServerError, HTTPErrorResp{
			Error: "DATABASE ERROR while processing the request.",
		})
		return
	}

	log.Debugf("Dynamic scoring is set to %t", config.Cfg.CompetitionInfo.DynamicScore)
	if config.Cfg.CompetitionInfo.DynamicScore {
		if err := database.MarkDynamicScoreDirty(challenge.ID, user.ID, now); err != nil {
			log.Errorf("failed to mark dynamic score dirty for challenge %s: %v", challenge.Name, err)
		} else {
			notifyDynamicScoreWorker()
		}
	}

	invalidateLeaderboardCaches()

	c.JSON(http.StatusOK, ChallengeSubmitResponse{
		Message: "Your challenge submission has been verified",
		Success: true,
	})
}
